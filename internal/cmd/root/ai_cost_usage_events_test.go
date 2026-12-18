package root

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/konnect/helpers"
)

func TestAICostUsageEventLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		command  string
		flag     string
		events   []string
		requests int32
	}{
		{"bounded", "get ai", "--limit=3", []string{"1", "2", "3"}, 2},
		{"page boundary", "list konnect ai", "--limit=2", []string{"1", "2"}, 1},
		{"default", "get ai", "", []string{"1", "2", "3", "4", "5"}, 3},
		{"explicit full history", "get ai", "--limit=0", []string{"1", "2", "3", "4", "5"}, 3},
		{"limit exceeds history", "get ai", "--limit=10", []string{"1", "2", "3", "4", "5"}, 3},
		{"negative limit", "get ai", "--limit=-1", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/ai-cost-management/events" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				call := requests.Add(1)
				query := r.URL.Query()
				wantCursor := []string{"", "second", "third"}
				if call > tc.requests || query.Get("page[size]") != "2" ||
					query.Get("page[after]") != wantCursor[call-1] {
					t.Errorf("unexpected page request %d: %s", call, r.URL)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				pages := []string{
					`{"data":[{"id":"1"},{"id":"2"}],"meta":{"page":{"size":2,"next":"?page%5Bafter%5D=second"}}}`,
					`{"data":[{"id":"3"},{"id":"4"}],"meta":{"page":{"size":2,"next":"?page%5Bafter%5D=third"}}}`,
					`{"data":[{"id":"5"}],"meta":{"page":{"size":2}}}`,
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, pages[call-1])
			}))
			t.Cleanup(server.Close)
			installRootTokenSDK(t, &helpers.KonnectSDK{SDK: sdk.New(sdk.WithServerURL(server.URL))})

			args := append(strings.Fields(tc.command), "cost-management", "usage-events",
				"--page-size", "2", "-o", "json")
			if tc.flag != "" {
				args = append(args, tc.flag)
			}
			result := executeRootForTest(t, args...)
			if got := requests.Load(); got != tc.requests {
				t.Errorf("got %d page requests, want %d", got, tc.requests)
			}
			if tc.events == nil {
				if result.exitCode == 0 || !strings.Contains(result.stderr, "--limit must be non-negative") {
					t.Fatalf("expected a validation error, got %+v", result)
				}
				return
			}
			if result.exitCode != 0 {
				t.Fatalf("usage-events failed: %s", result.stderr)
			}
			var events []struct {
				ID string `json:"id"`
			}
			requireNoError(t, json.Unmarshal([]byte(result.stdout), &events))
			ids := make([]string, 0, len(events))
			for _, event := range events {
				ids = append(ids, event.ID)
			}
			if !slices.Equal(ids, tc.events) {
				t.Errorf("got events %v, want %v", ids, tc.events)
			}
		})
	}
}
