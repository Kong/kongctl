package state

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	declerrors "github.com/kong/kongctl/internal/declarative/errors"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/util"
	"github.com/kong/kongctl/internal/util/pagination"
)

// PolicyACLAPI uses the organization-wide Policies client. The Gateway ACL
// client addresses consumer records in a workspace and cannot serve this API.
type PolicyACLAPI struct{ client *sdk.PoliciesAcls }

func NewPolicyACLAPI(client helpers.SDKAPI) *PolicyACLAPI {
	konnect, ok := client.(*helpers.KonnectSDK)
	if !ok || konnect == nil || konnect.SDK == nil || konnect.SDK.PoliciesAcls == nil {
		return nil
	}
	return &PolicyACLAPI{client: konnect.SDK.PoliciesAcls}
}

type PolicyACL struct {
	ID        string            `json:"id"`
	ManagedBy map[string]string `json:"managed_by"`
	resources.PolicyACLConfig
	// Response retains server-generated fields for structured read commands.
	Response map[string]any `json:"-"`
}

func decodePolicyACL(value *components.KongACL) (PolicyACL, error) {
	var acl PolicyACL
	if value == nil {
		return acl, fmt.Errorf("missing policy ACL response")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return acl, fmt.Errorf("invalid policy ACL response: %w", err)
	}
	if err := json.Unmarshal(data, &acl); err != nil {
		return acl, err
	}
	if !util.IsValidUUID(acl.ID) || (acl.Type != "definition" && acl.Type != "raw") {
		return acl, fmt.Errorf("incomplete policy ACL response")
	}
	if err := json.Unmarshal(data, &acl.Response); err != nil {
		return acl, err
	}
	if acl.Type == "definition" {
		acl.CedarPolicy = nil
	}
	return acl, nil
}

func (a *PolicyACLAPI) List(
	ctx context.Context,
	size int64,
	filter *components.KongACLFilterParameters,
) ([]PolicyACL, error) {
	if a == nil {
		return nil, fmt.Errorf("policy ACL client unavailable")
	}
	if size < 1 {
		return nil, fmt.Errorf("policy ACL page size must be positive")
	}
	// The global page size can exceed the Policies API limit.
	size = min(size, 100)
	request := operations.ListIdentityAclsRequest{Filter: filter, Page: &components.CursorPageParameters{Size: &size}}
	var tracker pagination.CursorTracker
	rows := []PolicyACL{}
	for {
		response, err := a.client.ListIdentityAcls(ctx, request)
		if err != nil {
			return nil, fmt.Errorf("list policy ACLs: %w", err)
		}
		page := response.GetListKongAcls()
		if page == nil || page.Data == nil || page.Meta.Page.Size < 1 {
			return nil, fmt.Errorf("incomplete policy ACL page")
		}
		for i := range page.Data {
			acl, err := decodePolicyACL(&page.Data[i])
			if err != nil {
				return nil, err
			}
			rows = append(rows, acl)
		}
		next, err := tracker.Next(page.Meta.Page.Next)
		if err != nil {
			return nil, err
		}
		if next == "" {
			return rows, nil
		}
		request.Page.After = &next
	}
}

func (a *PolicyACLAPI) Get(ctx context.Context, id string) (*PolicyACL, error) {
	if a == nil {
		return nil, fmt.Errorf("policy ACL client unavailable")
	}
	response, err := a.client.GetIdentityACL(ctx, id)
	if declerrors.ExtractStatusCodeFromError(err) == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get policy ACL %s: %w", id, err)
	}
	acl, err := decodePolicyACL(response.GetKongACL())
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(acl.ID, id) {
		return nil, fmt.Errorf("policy ACL response ID mismatch")
	}
	return &acl, nil
}

func policyACLRequest[T components.CreateACLBody | components.ReplaceACLBody](
	ctx context.Context,
	fields map[string]any,
) (T, error) {
	var body T
	data, err := json.Marshal(fields)
	if err != nil {
		return body, err
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return body, fmt.Errorf("invalid policy ACL payload")
	}
	if err := stampManagedByRequest(ctx, resources.ResourceTypePolicyACL, &body); err != nil {
		return body, err
	}
	return body, nil
}

func (a *PolicyACLAPI) Write(ctx context.Context, id string, fields map[string]any) (PolicyACL, error) {
	if a == nil {
		return PolicyACL{}, fmt.Errorf("policy ACL client unavailable")
	}
	if id == "" {
		body, err := policyACLRequest[components.CreateACLBody](ctx, fields)
		if err != nil {
			return PolicyACL{}, err
		}
		response, err := a.client.CreateIdentityACL(ctx, body)
		if err != nil {
			return PolicyACL{}, fmt.Errorf("create policy ACL: %w", err)
		}
		return decodePolicyACL(response.GetKongACL())
	}
	body, err := policyACLRequest[components.ReplaceACLBody](ctx, fields)
	if err != nil {
		return PolicyACL{}, err
	}
	response, err := a.client.ReplaceIdentityACL(ctx, id, body)
	if err != nil {
		return PolicyACL{}, fmt.Errorf("replace policy ACL %s: %w", id, err)
	}
	return decodePolicyACL(response.GetKongACL())
}

func (a *PolicyACLAPI) Delete(ctx context.Context, id string) error {
	if a == nil {
		return fmt.Errorf("policy ACL client unavailable")
	}
	_, err := a.client.DeleteIdentityACL(ctx, id)
	if declerrors.ExtractStatusCodeFromError(err) == http.StatusNotFound {
		return nil
	}
	return err
}
