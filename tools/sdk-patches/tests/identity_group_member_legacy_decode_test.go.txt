package components

import (
	"encoding/json"
	"testing"
)

func TestKongctlGroupMemberDecodesLegacyAndCurrentShapes(t *testing.T) {
	for name, test := range map[string]struct {
		payload  string
		wantType KongGroupMemberType
		wantID   string
	}{
		"legacy principal (type only)": {
			`{"id":"legacy-principal","type":"principal"}`,
			KongGroupMemberTypePrincipal, "legacy-principal",
		},
		"legacy group (type only)": {
			`{"id":"legacy-group","type":"group"}`,
			KongGroupMemberTypeGroup, "legacy-group",
		},
		"current principal (entity_type and kind)": {
			`{"id":"current-principal","type":"principal","entity_type":"principal","kind":"user"}`,
			KongGroupMemberTypePrincipal, "current-principal",
		},
		"current group (entity_type and kind)": {
			`{"id":"current-group","type":"group","entity_type":"group","kind":"group"}`,
			KongGroupMemberTypeGroup, "current-group",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var member KongGroupMember
			if err := json.Unmarshal([]byte(test.payload), &member); err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if member.Type != test.wantType {
				t.Fatalf("Type = %v, want %v", member.Type, test.wantType)
			}
			var id string
			switch {
			case member.KongPrincipalEntityGroupMember != nil:
				id = member.KongPrincipalEntityGroupMember.ID
			case member.KongGroupEntityGroupMember != nil:
				id = member.KongGroupEntityGroupMember.ID
			default:
				t.Fatal("no union member populated")
			}
			if id != test.wantID {
				t.Fatalf("ID = %q, want %q", id, test.wantID)
			}
		})
	}
}
