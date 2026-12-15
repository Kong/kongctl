package components

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestKongctlEmptyAuditWebhookPatchStaysEmpty(t *testing.T) {
	encoded, err := json.Marshal(UpdatePortalAuditLogWebhook{})
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 {
		t.Fatalf("empty PATCH added fields: %v", body)
	}
}

func TestKongctlAIGatewayModelListedPreservesOmission(t *testing.T) {
	if _, ok := reflect.TypeFor[AIGatewayModelModelConfig]().FieldByName("Listed"); !ok {
		t.Skip("SDK predates model visibility")
	}
	for _, input := range []string{`{"route":{}}`, `{"route":{},"listed":false}`, `{"route":{},"listed":true}`} {
		var model AIGatewayModelModelConfig
		if err := json.Unmarshal([]byte(input), &model); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(model)
		if err != nil {
			t.Fatal(err)
		}
		var got, want struct {
			Listed *bool `json:"listed"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(input), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("marshal %s = %s, want the same listed value", input, data)
		}
	}
}

func TestKongctlPatchedBooleansPreserveExplicitValues(t *testing.T) {
	for _, value := range []*bool{nil, new(false), new(true)} {
		for name, test := range map[string]struct {
			request any
			field   string
		}{
			"backend TLS":              {BackendClusterTLS{InsecureSkipVerify: value}, "insecure_skip_verify"},
			"email":                    {PatchCustomPortalEmailTemplatePayload{Enabled: value}, "enabled"},
			"webhook":                  {UpdatePortalAuditLogWebhook{Enabled: value}, "enabled"},
			"identity provider":        {UpdateIdentityProvider{Enabled: value}, "enabled"},
			"portal identity provider": {PortalUpdateIdentityProvider{Enabled: value}, "enabled"},
			"DCR":                      {UpdateDcrConfigHTTPInRequest{AllowMultipleCredentials: value}, "allow_multiple_credentials"},
			"portal authentication":    {UpdatePortal{AuthenticationEnabled: value}, "authentication_enabled"},
			"portal RBAC":              {UpdatePortal{RbacEnabled: value}, "rbac_enabled"},
			"portal SIPR":              {UpdatePortal{SiprEnabled: value}, "sipr_enabled"},
			"portal developers":        {UpdatePortal{AutoApproveDevelopers: value}, "auto_approve_developers"},
			"portal applications":      {UpdatePortal{AutoApproveApplications: value}, "auto_approve_applications"},
			"portal PII":               {UpdatePortal{NotificationsDeveloperPiiVisibilityEnabled: value}, "notifications_developer_pii_visibility_enabled"},
			"key-auth import":          {PartialAppAuthStrategyConfigKeyAuth{AllowKeyImport: value}, "allow_key_import"},
		} {
			t.Run(name, func(t *testing.T) {
				data, err := json.Marshal(test.request)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]any
				if err := json.Unmarshal(data, &fields); err != nil {
					t.Fatal(err)
				}
				actual, present := fields[test.field]
				if value == nil {
					if present {
						t.Fatalf("unset %s serialized: %s", test.field, data)
					}
				} else if !present || actual != *value {
					t.Fatalf("%s = %v, want %v: %s", test.field, actual, *value, data)
				}
			})
		}
	}
}
