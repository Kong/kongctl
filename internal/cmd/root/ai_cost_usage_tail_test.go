package root

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/konnect/helpers"
)

func TestTailRequiresResource(t *testing.T) {
	result := executeRootForTest(t, "tail")
	if result.exitCode == 0 || !strings.Contains(result.stderr, "requires a subcommand") ||
		!strings.Contains(result.stderr, "audit-logs") || !strings.Contains(result.stderr, "ai") {
		t.Fatalf("expected a resource suggestion, got %+v", result)
	}
}

func TestAICostUsageEventTailOutputFormats(t *testing.T) {
	path := []string{"tail", "ai", "cost-management", "usage-events"}
	help := executeRootForTest(t, append(path, "--help")...)
	if help.exitCode != 0 || !strings.Contains(help.stdout, "[ text|jsonl ]") {
		t.Fatalf("tail help must show its supported formats: %+v", help)
	}
	result := executeRootForTest(t, append(path, "-o", "json")...)
	if result.exitCode == 0 || !strings.Contains(result.stderr, "must be one of [text jsonl]") {
		t.Fatalf("tail should reject a JSON array: %+v", result)
	}
	t.Setenv("KONGCTL_DEFAULT_KONNECT_PAGE_SIZE", "500")
	result = executeRootForTest(t, append(path, "-o", "text")...)
	if result.exitCode == 0 || !strings.Contains(result.stderr, "--page-size (konnect.page-size)") {
		t.Fatalf("expected the page-size error to identify the config key: %+v", result)
	}
}

func TestAICostUsageEventTail(t *testing.T) {
	for _, tc := range []struct {
		lines string
		want  string
	}{
		{lines: "2", want: "a\nb\nc\nb\n"},
		{lines: "0", want: "c\nb\n"},
	} {
		t.Run("lines="+tc.lines, func(t *testing.T) {
			t.Setenv("KONGCTL_DEFAULT_OUTPUT", "json")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			type event struct {
				ID     string `json:"id"`
				Source string `json:"source"`
			}
			old := []event{{"b", "one"}, {"a", "one"}, {"older", "one"}}
			recent := []event{{"b", "two"}, {"c", "one"}}
			requests := 0
			client := usageEventTestClient(func(r *http.Request) (*http.Response, error) {
				requests++
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "application/json")
				switch requests {
				case 2:
					w.WriteHeader(http.StatusServiceUnavailable)
					return w.Result(), nil
				case 7:
					cancel()
					return nil, context.Canceled
				}
				items := old
				next, wantCursor := "", ""
				switch requests {
				case 3, 5:
					items, next = recent, "second"
				case 4, 6:
					wantCursor, next = "second", "older"
				}
				query := r.URL.Query()
				if query.Get("page[after]") != wantCursor || query.Get("page[size]") != "10" {
					t.Errorf("unexpected request %d: %s", requests, r.URL)
				}
				page := map[string]any{"size": 10, "next": next}
				err := json.NewEncoder(w).Encode(map[string]any{"data": items, "meta": map[string]any{"page": page}})
				return w.Result(), err
			})
			installRootTokenSDK(t, &helpers.KonnectSDK{SDK: sdk.New(sdk.WithClient(client))})
			result := executeRootForTestContext(ctx, t, "tail", "ai", "cost-management", "usage-events",
				"-n", tc.lines, "--poll-interval", "1ms", "-o", "jsonl", "--jq", ".id", "-r")
			if result.exitCode != 0 || result.stdout != tc.want || requests != 7 ||
				!strings.Contains(result.stderr, "Usage-event poll failed") {
				t.Fatalf("tail made %d requests and got %+v, want output %q", requests, result, tc.want)
			}
		})
	}
}

func TestAICostUsageEventTailReportsGap(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	requests := 0
	client := usageEventTestClient(func(r *http.Request) (*http.Response, error) {
		requests++
		if requests == 12 {
			if r.URL.Query().Get("page[after]") != "" {
				t.Error("poll should restart from the head after the tenth page")
			}
			cancel()
			return nil, context.Canceled
		}
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "application/json")
		next := "page-" + strconv.Itoa(requests)
		if requests == 1 {
			next = ""
		}
		_, err := fmt.Fprintf(w,
			`{"data":[{"id":"%d","source":"one"}],"meta":{"page":{"size":1,"next":%q}}}`, requests, next)
		return w.Result(), err
	})
	installRootTokenSDK(t, &helpers.KonnectSDK{SDK: sdk.New(sdk.WithClient(client))})
	result := executeRootForTestContext(ctx, t, "tail", "konnect", "ai", "cost-management", "usage-events",
		"--poll-interval", "1ms", "--page-size", "1", "-o", "jsonl", "--jq", ".id", "-r")
	if result.exitCode != 0 || result.stdout != "1\n11\n10\n9\n8\n7\n6\n5\n4\n3\n2\n" ||
		!strings.Contains(result.stderr, "Possible usage-event gap") {
		t.Fatalf("unexpected tail result: %+v", result)
	}
}
