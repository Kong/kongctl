package root

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"sigs.k8s.io/yaml"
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

type usageEventTestClient func(*http.Request) (*http.Response, error)

func (f usageEventTestClient) Do(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestAICostUsageEventStreaming(t *testing.T) {
	for _, tc := range []struct {
		name, format, limit, command  string
		pageSize, pages               int
		wantPages, events             int
		pageLimited, fail, configured bool
	}{
		{name: "default event cap", format: "json", pageSize: 30, pages: 12, wantPages: 4, events: 100},
		{
			name: "default page cap", format: "yaml", pageSize: 1, pages: 12, wantPages: 10, events: 10,
			pageLimited: true,
		},
		{name: "exactly ten pages", format: "text", pageSize: 1, pages: 10, wantPages: 10, events: 10},
		{name: "explicit limit", format: "jsonl", limit: "--limit=11", pageSize: 1, pages: 12, wantPages: 11, events: 11},
		{name: "full history", format: "jsonl", limit: "--limit=0", pageSize: 10, pages: 12, wantPages: 12, events: 120},
		{name: "later request fails", format: "jsonl", pageSize: 1, pages: 2, wantPages: 2, events: 1, fail: true},
		{name: "empty JSON sequence", format: "json", pageSize: 1, pages: 0, wantPages: 1},
		{name: "empty YAML sequence", format: "yaml", pageSize: 1, pages: 0, wantPages: 1},
		{name: "empty JSON Lines", format: "jsonl", pageSize: 1, pages: 0, wantPages: 1},
		{name: "list JSON Lines", command: "list", format: "jsonl", pageSize: 1, pages: 2, wantPages: 2, events: 2},
		{
			name: "explicit list JSON Lines", command: "list konnect",
			format: "jsonl", pageSize: 1, pages: 2, wantPages: 2, events: 2,
		},
		{
			name: "get configured JSON Lines", command: "get konnect", configured: true,
			format: "jsonl", pageSize: 1, pages: 2, wantPages: 2, events: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := usageEventTestClient(func(r *http.Request) (*http.Response, error) {
				requests++
				if requests == 2 && !strings.Contains(streams.Out.(*bytes.Buffer).String(), "first-event") {
					t.Error("first event must be written before the second page is requested")
				}
				w := httptest.NewRecorder()
				if requests > tc.wantPages || (requests == 2 && tc.fail) {
					w.WriteHeader(http.StatusBadRequest)
					return w.Result(), nil
				}
				query := r.URL.Query()
				wantCursor := ""
				if requests > 1 {
					wantCursor = strconv.Itoa(requests - 1)
				}
				if query.Get("page[after]") != wantCursor || query.Get("page[size]") != strconv.Itoa(tc.pageSize) {
					t.Errorf("unexpected query for page %d: %s", requests, r.URL)
				}
				events := make([]map[string]string, 0, tc.pageSize)
				if tc.pages > 0 {
					for i := range tc.pageSize {
						id := strconv.Itoa((requests-1)*tc.pageSize + i)
						if requests == 1 && i == 0 {
							id = "first-event"
						}
						events = append(events, map[string]string{"id": id})
					}
				}
				page := map[string]any{"size": tc.pageSize}
				if requests < tc.pages {
					page["next"] = "?page%5Bafter%5D=" + strconv.Itoa(requests)
				}
				w.Header().Set("Content-Type", "application/json")
				err := json.NewEncoder(w).Encode(map[string]any{"data": events, "meta": map[string]any{"page": page}})
				return w.Result(), err
			})
			installRootTokenSDK(t, &helpers.KonnectSDK{SDK: sdk.New(sdk.WithClient(client))})

			command := tc.command
			if command == "" {
				command = "get"
			}
			args := append(strings.Fields(command), "ai", "cost-management", "usage-events",
				"--page-size", strconv.Itoa(tc.pageSize))
			if tc.configured {
				t.Setenv("KONGCTL_DEFAULT_OUTPUT", tc.format)
			} else {
				args = append(args, "-o", tc.format)
			}
			if tc.limit != "" {
				args = append(args, tc.limit)
			}
			result := executeRootForTest(t, args...)
			if requests != tc.wantPages {
				t.Errorf("got %d page requests, want %d", requests, tc.wantPages)
			}
			if (result.exitCode != 0) != tc.fail {
				t.Fatalf("unexpected exit code %d: %s", result.exitCode, result.stderr)
			}
			if got := strings.Contains(result.stderr, "Stopped after 10 pages."); got != tc.pageLimited {
				t.Errorf("unexpected stderr: %q", result.stderr)
			}

			var events []struct {
				ID string `json:"id"`
			}
			if tc.format == "jsonl" {
				for line := range strings.Lines(result.stdout) {
					var event struct {
						ID string `json:"id"`
					}
					requireNoError(t, json.Unmarshal([]byte(line), &event))
					events = append(events, event)
				}
			} else {
				requireNoError(t, yaml.Unmarshal([]byte(result.stdout), &events))
				if tc.events == 0 && events == nil {
					t.Errorf("empty output must be a sequence, got %q", result.stdout)
				}
			}
			if len(events) != tc.events {
				t.Fatalf("got %d events, want %d", len(events), tc.events)
			}
			for i, event := range events {
				want := strconv.Itoa(i)
				if i == 0 {
					want = "first-event"
				}
				if event.ID != want {
					t.Errorf("event %d: got id %q, want %q", i, event.ID, want)
				}
			}
		})
	}
}

func TestAICostUsageEventRejectsColumns(t *testing.T) {
	for _, format := range []string{"text", "jsonl"} {
		t.Run(format, func(t *testing.T) {
			result := executeRootForTest(t, "get", "ai", "cost-management", "usage-events",
				"-o", format, "--columns", "ID=.id")
			if result.exitCode == 0 || !strings.Contains(result.stderr, "--columns") || result.stdout != "" {
				t.Fatalf("expected --columns to be rejected, got %+v", result)
			}
		})
	}
}

func TestAICostUsageEventJQ(t *testing.T) {
	for _, tc := range []struct {
		name, format, filter, want, wantError string
		raw                                   bool
		wantPages                             int
	}{
		{
			name: "JSON filters the array", format: "json",
			filter: "map(.id) | reverse", want: "[\n  \"2\",\n  \"1\"\n]\n", wantPages: 2,
		},
		{
			name: "YAML filters the array", format: "yaml",
			filter: "length", want: "2\n", wantPages: 2,
		},
		{
			name: "JSON Lines skips empty results and emits each value", format: "jsonl",
			filter: `select(.id == "1") | .id, "extra"`, want: "\"1\"\n\"extra\"\n", wantPages: 2,
		},
		{
			name: "JSON Lines raw strings", format: "jsonl",
			filter: ".id", raw: true, want: "1\n2\n", wantPages: 2,
		},
		{
			name: "JSON Lines rejects invalid filter before fetching", format: "jsonl",
			filter: ".[", wantError: "invalid jq expression",
		},
		{
			name: "JSON rejects invalid filter before fetching", format: "json",
			filter: ".[", wantError: "invalid jq expression",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := usageEventTestClient(func(_ *http.Request) (*http.Response, error) {
				requests++
				if requests == 2 && tc.format == "jsonl" && streams.Out.(*bytes.Buffer).Len() == 0 {
					t.Error("expected filtered output before requesting the second page")
				}
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "application/json")
				if requests > 2 {
					w.WriteHeader(http.StatusBadRequest)
					return w.Result(), nil
				}
				_, err := fmt.Fprintf(w, `{"data":[{"id":"%d"}],"meta":{"page":{"size":1,"next":"cursor-%d"}}}`,
					requests, requests)
				return w.Result(), err
			})
			installRootTokenSDK(t, &helpers.KonnectSDK{SDK: sdk.New(sdk.WithClient(client))})
			args := []string{
				"get", "ai", "cost-management", "usage-events", "--limit", "2", "--page-size", "1",
				"-o", tc.format, "--jq", tc.filter,
			}
			if tc.raw {
				args = append(args, "-r")
			}
			result := executeRootForTest(t, args...)
			if requests != tc.wantPages {
				t.Errorf("got %d page requests, want %d", requests, tc.wantPages)
			}
			if tc.wantError != "" {
				if result.exitCode == 0 || !strings.Contains(result.stderr, tc.wantError) || result.stdout != "" {
					t.Fatalf("unexpected result for invalid jq filter: %+v", result)
				}
				return
			}
			if result.exitCode != 0 || result.stdout != tc.want {
				t.Fatalf("got %q, want %q, stderr %q", result.stdout, tc.want, result.stderr)
			}
		})
	}
}
