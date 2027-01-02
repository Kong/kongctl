package decerrors

import (
	"fmt"
	"testing"

	kkErrors "github.com/Kong/sdk-konnect-go/models/sdkerrors"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/require"
)

func TestExtractStatusCodeFromTypedAndWrappedSDKErrors(t *testing.T) {
	require.Equal(t, 404, ExtractStatusCodeFromError(fmt.Errorf("get resource: %w",
		&kkErrors.NotFoundError{Status: 404})))
	require.Equal(t, 403, ExtractStatusCodeFromError(fmt.Errorf("get resource: %w",
		&kkErrors.SDKError{StatusCode: 403})))
	require.Equal(t, 429, ExtractStatusCodeFromError(fmt.Errorf("request returned HTTP 429")))
}

func TestMCPValidationDetailsPreserveCause(t *testing.T) {
	for _, code := range []int{400, 422} {
		cause := &kkErrors.SDKError{StatusCode: code, Body: fmt.Sprintf(`{
			"status":%d,"detail":"Invalid MCP Server configuration",
			"invalid_parameters":[{"field":"config.upstream.auth","reason":"requires runtime 2.4"}]
		}`, code)}
		err := EnhanceAPIError(cause, APIErrorContext{
			ResourceType: string(resources.ResourceTypeAIGatewayMCPServer), ResourceName: "tools",
			Operation: "create", StatusCode: code,
		})
		require.ErrorIs(t, err, cause)
		require.ErrorContains(t, err, "Invalid MCP Server configuration")
		require.ErrorContains(t, err, "config.upstream.auth: requires runtime 2.4")
		require.NotContains(t, err.Error(), `"invalid_parameters"`)
	}
	for _, body := range []string{"not JSON", `{"status":400}`, `{"status":403,"detail":"Forbidden"}`} {
		cause := &kkErrors.SDKError{Body: body}
		_, err := mcpServerValidationDetails(cause, 0)
		require.Same(t, cause, err, "unrecognized and non-validation errors retain their original representation")
	}
}
