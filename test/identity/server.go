// Package identity provides a fake OIDC server for authentication flow tests.
package identity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

const BaseURL = "https://test.identity.konghq.com"

// Server routes trusted HTTPS identity URLs to an in-process httptest server.
// URL validation remains enabled in the production code under test.
type Server struct {
	*httptest.Server
	Client             *http.Client
	mu                 sync.Mutex
	calls              map[string]int
	Discovery          map[string]any
	Registration       map[string]any
	RegistrationStatus int
	Token              func(http.ResponseWriter, *http.Request)
	Revoke             func(http.ResponseWriter, *http.Request)
	Register           func(*http.Request)
}

func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{
		calls: map[string]int{}, RegistrationStatus: http.StatusCreated,
		Discovery: map[string]any{
			"issuer": BaseURL + "/auth", "authorization_endpoint": BaseURL + "/authorize",
			"token_endpoint": BaseURL + "/token", "registration_endpoint": BaseURL + "/register",
			"revocation_endpoint": BaseURL + "/revoke", "code_challenge_methods_supported": []string{"S256"},
		}, Registration: map[string]any{"client_id": "public-client", "client_secret": "discard-this-secret"},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	target, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: rewriteTransport{target: target, wrapped: s.Server.Client().Transport}}
	t.Cleanup(s.Close)
	return s
}

func (s *Server) Calls(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[path]
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.calls[r.URL.Path]++
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/auth/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(s.Discovery)
	case "/register":
		if s.Register != nil {
			s.Register(r)
		}
		w.WriteHeader(s.RegistrationStatus)
		_ = json.NewEncoder(w).Encode(s.Registration)
	case "/token":
		if s.Token != nil {
			s.Token(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access", "refresh_token": "refresh",
			"expires_in": 300, "scope": "konnect:read konnect:write",
		})
	case "/revoke":
		if s.Revoke != nil {
			s.Revoke(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

type rewriteTransport struct {
	target  *url.URL
	wrapped http.RoundTripper
}

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copyReq := req.Clone(req.Context())
	copyReq.URL.Scheme = r.target.Scheme
	copyReq.URL.Host = r.target.Host
	return r.wrapped.RoundTrip(copyReq)
}
