package identity

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoopbackRedirectMatching(t *testing.T) {
	for _, endpoint := range []string{"/authorize", "/token"} {
		t.Run(endpoint, func(t *testing.T) {
			server := New(t)
			client := *server.Client
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			for _, redirect := range []struct {
				uri      string
				accepted bool
			}{
				{uri: RegisteredRedirectURI, accepted: true},
				{uri: "http://127.0.0.1:43210/callback", accepted: true},
				{uri: "http://127.0.0.1:54321/callback", accepted: true},
				{uri: "http://127.0.0.1:43210/other"},
				{uri: "http://localhost:43210/callback"},
				{uri: "http://127.0.0.2:43210/callback"},
				{uri: "https://127.0.0.1:43210/callback"},
				{uri: "http://127.0.0.1:43210/callback?extra=value"},
				{uri: "http://127.0.0.1:43210/callback#fragment"},
				{uri: "http://user@127.0.0.1:43210/callback"},
				{uri: ""},
			} {
				t.Run(redirect.uri, func(t *testing.T) {
					values := url.Values{
						"redirect_uri": {redirect.uri},
						"grant_type":   {"authorization_code"},
						"state":        {"state"},
					}
					var response *http.Response
					var err error
					if endpoint == "/authorize" {
						response, err = client.Get(BaseURL + endpoint + "?" + values.Encode())
					} else {
						response, err = client.PostForm(BaseURL+endpoint, values)
					}
					require.NoError(t, err)
					defer response.Body.Close()
					expected := http.StatusBadRequest
					if redirect.accepted {
						expected = http.StatusOK
						if endpoint == "/authorize" {
							expected = http.StatusFound
						}
					}
					require.Equal(t, expected, response.StatusCode)
				})
			}
		})
	}
}

func TestRegistrationRequiresPortIndependentLoopback(t *testing.T) {
	server := New(t)
	for _, uri := range []string{RegisteredRedirectURI, "http://127.0.0.1:43210/callback"} {
		values := `{"redirect_uris":["` + uri + `"]}`
		response, err := server.Client.Post(BaseURL+"/register", "application/json", strings.NewReader(values))
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, response.Body)
		require.NoError(t, err)
		response.Body.Close()
		expected := http.StatusBadRequest
		if uri == RegisteredRedirectURI {
			expected = http.StatusCreated
		}
		require.Equal(t, expected, response.StatusCode)
	}
}
