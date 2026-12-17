package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/meta"
	"github.com/kong/kongctl/internal/util/httpheaders"
)

const (
	// LoginModeEnv selects only the login flow, not stored credential refresh.
	LoginModeEnv             = "KONGCTL_LOGIN_MODE"
	ConnectedAppsMode        = "connected-apps"
	connectedAppsRedirectURI = "http://127.0.0.1/callback"
	ConnectedAppsTimeout     = 5 * time.Minute
)

// ParseLoginMode parses the experimental login gate. Other commands must use
// the mode in the saved credential instead.
func ParseLoginMode(value string) (string, error) {
	switch value {
	case "", "device":
		return "device", nil
	case ConnectedAppsMode:
		return value, nil
	default:
		return "", fmt.Errorf("invalid %s %q (allowed: device, connected-apps)", LoginModeEnv, value)
	}
}

type identityDiscovery struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	ChallengeMethods      []string `json:"code_challenge_methods_supported"`
}

type clientRegistration struct {
	Issuer       string    `json:"issuer"`
	ClientID     string    `json:"client_id"`
	RedirectURI  string    `json:"redirect_uri"`
	RegisteredAt time.Time `json:"registered_at"`
}

func clientFilePath(cfg config.Hook) string {
	return filepath.Join(filepath.Dir(cfg.GetPath()), fmt.Sprintf(".%s-konnect-client.json", cfg.GetProfile()))
}

// identityClient prevents redirects from bypassing endpoint validation. It does
// not use the API logging transport: OAuth payloads contain secrets.
func identityClient(client *http.Client) *http.Client {
	copyClient := *client
	copyClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return &copyClient
}

func discoverIdentity(ctx context.Context, client *http.Client, base string) (*identityDiscovery, error) {
	if err := ValidateKonnectURL(base); err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(base, "/") + "/auth/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var discovery identityDiscovery
	if err := identityJSON(client, req, &discovery); err != nil {
		return nil, fmt.Errorf("discover identity: %w", err)
	}
	if discovery.RegistrationEndpoint == "" {
		return nil, errors.New("identity discovery has no registration endpoint")
	}
	if !slices.Contains(discovery.ChallengeMethods, "S256") {
		return nil, errors.New("identity discovery does not support PKCE S256")
	}
	endpoints := []string{
		discovery.Issuer, discovery.AuthorizationEndpoint, discovery.TokenEndpoint,
		discovery.RegistrationEndpoint,
	}
	if discovery.RevocationEndpoint != "" {
		endpoints = append(endpoints, discovery.RevocationEndpoint)
	}
	for _, endpoint := range endpoints {
		if err := ValidateKonnectURL(endpoint); err != nil {
			return nil, fmt.Errorf("invalid identity discovery endpoint: %w", err)
		}
	}
	return &discovery, nil
}

// OAuth errors deliberately omit response bodies and descriptions, which can
// contain credentials echoed by a server.
type oauthError struct {
	code   string
	status int
}

func (e *oauthError) Error() string {
	return fmt.Sprintf("OAuth request failed with HTTP %d (%s)", e.status, e.code)
}

func oauthErrorCode(err error, code string) bool {
	var e *oauthError
	return errors.As(err, &e) && e.code == code
}

func identityJSON(client *http.Client, req *http.Request, result any) error {
	httpheaders.SetUserAgent(req, meta.UserAgent())
	resp, err := identityClient(client).Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return req.Context().Err()
		}
		return errors.New("identity request failed; check the network connection")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var body struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body)
		// Only known error codes can enter logs or terminal output.
		code := "request_failed"
		if slices.Contains(
			[]string{
				"invalid_client",
				"invalid_grant",
				"access_denied",
				"invalid_request",
				"invalid_scope",
				"server_error",
			},
			body.Error,
		) {
			code = body.Error
		}
		return &oauthError{code: code, status: resp.StatusCode}
	}
	if result == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result); err != nil {
		return errors.New("invalid identity response")
	}
	return nil
}

func registerClient(
	ctx context.Context,
	cfg config.Hook,
	client *http.Client,
	discovery *identityDiscovery,
	name string,
) (*clientRegistration, error) {
	var record clientRegistration
	if data, err := os.ReadFile(clientFilePath(cfg)); err == nil {
		if json.Unmarshal(data, &record) == nil && record.Issuer == discovery.Issuer && record.ClientID != "" &&
			record.RedirectURI == connectedAppsRedirectURI &&
			!record.RegisteredAt.IsZero() {
			return &record, nil
		}
	}
	if name == "" {
		name = fmt.Sprintf("kongctl (%s)", cfg.GetProfile())
	}
	body, err := json.Marshal(map[string]any{
		"client_name":                name,
		"application_type":           "native",
		"token_endpoint_auth_method": "none",
		"redirect_uris":              []string{connectedAppsRedirectURI},
		"scope":                      "konnect:read konnect:write",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, discovery.RegistrationEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// Decode only the public identifier. A returned client_secret is discarded.
	var response struct {
		ClientID string `json:"client_id"`
	}
	if err := identityJSON(client, req, &response); err != nil {
		return nil, fmt.Errorf("register connected-apps client: %w", err)
	}
	if response.ClientID == "" {
		return nil, errors.New("registration response has no client_id")
	}
	record = clientRegistration{
		Issuer:       discovery.Issuer,
		ClientID:     response.ClientID,
		RedirectURI:  connectedAppsRedirectURI,
		RegisteredAt: time.Now(),
	}
	if err := atomicJSON(clientFilePath(cfg), &record); err != nil {
		return nil, err
	}
	return &record, nil
}

type callbackResult struct {
	code string
	err  error
}

// BrowserAuthorization owns the loopback listener until Close. Wait exchanges
// the first callback, with the original redirect URI and PKCE verifier.
type BrowserAuthorization struct {
	URL                string
	server             *http.Server
	listener           net.Listener
	result             chan callbackResult
	received           atomic.Bool
	state              string
	verifier           string
	redirectURI        string
	clientID           string
	tokenEndpoint      string
	revocationEndpoint string
	client             *http.Client
	cfg                config.Hook
}

func BeginConnectedApps(
	ctx context.Context,
	cfg config.Hook,
	client *http.Client,
	base, name string,
) (*BrowserAuthorization, error) {
	discovery, err := discoverIdentity(ctx, client, base)
	if err != nil {
		return nil, err
	}
	record, err := registerClient(ctx, cfg, client, discovery, name)
	if err != nil {
		return nil, err
	}
	verifierBytes := make([]byte, 32)
	if _, err := rand.Read(verifierBytes); err != nil {
		return nil, err
	}
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	flow := &BrowserAuthorization{
		listener:           listener,
		result:             make(chan callbackResult, 1),
		state:              base64.RawURLEncoding.EncodeToString(stateBytes),
		verifier:           base64.RawURLEncoding.EncodeToString(verifierBytes),
		redirectURI:        "http://" + listener.Addr().String() + "/callback",
		clientID:           record.ClientID,
		tokenEndpoint:      discovery.TokenEndpoint,
		revocationEndpoint: discovery.RevocationEndpoint,
		client:             client,
		cfg:                cfg,
	}
	challenge := sha256.Sum256([]byte(flow.verifier))
	endpoint, _ := url.Parse(discovery.AuthorizationEndpoint) // Validated by discovery.
	query := endpoint.Query()
	for key, value := range map[string]string{
		"response_type":         "code",
		"client_id":             record.ClientID,
		"redirect_uri":          flow.redirectURI,
		"scope":                 "openid offline_access konnect:read konnect:write",
		"state":                 flow.state,
		"code_challenge":        base64.RawURLEncoding.EncodeToString(challenge[:]),
		"code_challenge_method": "S256",
	} {
		query.Set(key, value)
	}
	endpoint.RawQuery = query.Encode()
	flow.URL = endpoint.String()
	flow.server = &http.Server{Handler: http.HandlerFunc(flow.callback), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := flow.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case flow.result <- callbackResult{err: errors.New("login callback listener failed")}:
			default:
			}
		}
	}()
	return flow, nil
}

func (f *BrowserAuthorization) Close() {
	_ = f.server.Close()
	_ = f.listener.Close()
}

func (f *BrowserAuthorization) callback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/callback" {
		http.NotFound(w, r)
		return
	}
	query := r.URL.Query()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	const failurePage = "Login failed. Return to kongctl."
	if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(f.state)) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, failurePage)
		return
	}
	result := callbackResult{code: query.Get("code")}
	switch {
	case query.Get("error") != "":
		result.err = fmt.Errorf("authorization failed: %s: %s", query.Get("error"), query.Get("error_description"))
	case result.code == "":
		result.err = errors.New("login callback has no authorization code")
	}
	if !f.received.CompareAndSwap(false, true) {
		http.Error(w, "Login callback already received.", http.StatusConflict)
		return
	}
	if result.err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, failurePage)
	} else {
		_, _ = io.WriteString(w, "Login complete. Return to kongctl.")
	}
	_ = http.NewResponseController(w).Flush()
	f.result <- result
}

func (f *BrowserAuthorization) Wait(ctx context.Context) (*AccessToken, error) {
	return f.wait(ctx, ConnectedAppsTimeout)
}

func (f *BrowserAuthorization) wait(ctx context.Context, authorizationTimeout time.Duration) (*AccessToken, error) {
	defer f.Close()
	authorizationCtx, cancel := context.WithTimeout(ctx, authorizationTimeout)
	defer cancel()
	select {
	case <-authorizationCtx.Done():
		if errors.Is(authorizationCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("login timed out; retry, or unset %s to use device login", LoginModeEnv)
		}
		return nil, authorizationCtx.Err()
	case result := <-f.result:
		cancel()
		if result.err != nil {
			return nil, result.err
		}
		exchangeCtx, exchangeCancel := context.WithTimeout(ctx, 30*time.Second)
		defer exchangeCancel()
		token, err := exchangeConnectedToken(exchangeCtx, f.client, f.tokenEndpoint, f.clientID, url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {result.code},
			"redirect_uri":  {f.redirectURI},
			"code_verifier": {f.verifier},
		})
		if err == nil {
			token.RevocationEndpoint = f.revocationEndpoint
		}
		return token, handleConnectedTokenError(f.cfg, err)
	}
}

func exchangeConnectedToken(
	ctx context.Context,
	client *http.Client,
	endpoint, clientID string,
	values url.Values,
) (*AccessToken, error) {
	if err := ValidateKonnectURL(endpoint); err != nil {
		return nil, err
	}
	if clientID == "" {
		return nil, errors.New("connected-apps credential has no client_id; run login again")
	}
	values.Set("client_id", clientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var response AccessTokenResponse
	if err := identityJSON(client, req, &response); err != nil {
		return nil, err
	}
	if response.AuthToken == "" {
		return nil, errors.New("identity response has no access token")
	}
	if response.RefreshToken == "" {
		switch values.Get("grant_type") {
		case "authorization_code":
			return nil, errors.New("identity response has no refresh token")
		case "refresh_token":
			response.RefreshToken = values.Get("refresh_token")
		}
	}
	if secs, err := jwtExpiresIn(response.AuthToken); err == nil {
		response.ExpiresAfter = secs
	}
	return &AccessToken{
		Token:         &response,
		ReceivedAt:    time.Now(),
		AuthMode:      ConnectedAppsMode,
		ClientID:      clientID,
		TokenEndpoint: endpoint,
	}, nil
}

func handleConnectedTokenError(cfg config.Hook, err error) error {
	if oauthErrorCode(err, "invalid_client") {
		if removeErr := os.Remove(clientFilePath(cfg)); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("invalid_client; run login again (remove client record: %w)", removeErr)
		}
		return fmt.Errorf("%w; run login again", err)
	}
	return err
}

// RevokeConnectedApps revokes a saved connected-apps refresh token. Callers
// treat errors as best effort and still remove the local credential.
func RevokeConnectedApps(ctx context.Context, cfg config.Hook, client *http.Client) error {
	token, err := loadAccessTokenFromDisk(credentialFilePath(cfg))
	if err != nil {
		return err
	}
	if token.AuthMode != ConnectedAppsMode {
		return nil
	}
	if token.RevocationEndpoint == "" {
		return nil
	}
	if err := ValidateKonnectURL(token.RevocationEndpoint); err != nil {
		return err
	}
	if token.Token == nil {
		return errors.New("stored credential has no token")
	}
	values := url.Values{
		"token":           {token.Token.RefreshToken},
		"token_type_hint": {"refresh_token"},
		"client_id":       {token.ClientID},
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		token.RevocationEndpoint,
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return identityJSON(client, req, nil)
}

// HasConnectedAppsCredential selects logout behavior without consulting the login gate.
func HasConnectedAppsCredential(cfg config.Hook) bool {
	token, err := loadAccessTokenFromDisk(credentialFilePath(cfg))
	return err == nil && token.AuthMode == ConnectedAppsMode
}
