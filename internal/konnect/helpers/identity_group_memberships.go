package helpers

import (
	"context"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/util"
	"github.com/kong/kongctl/internal/util/pagination"
)

type IdentityGroupMembershipsReader interface {
	ListGroupMembership(context.Context, kkOps.ListGroupMembershipRequest, ...kkOps.Option) (
		*kkOps.ListGroupMembershipResponse, error,
	)
	GetGroupMembershipEntry(context.Context, kkOps.GetGroupMembershipEntryRequest, ...kkOps.Option) (
		*kkOps.GetGroupMembershipEntryResponse, error,
	)
}

// IdentityGroupMemberID returns the ID of whichever union member (principal or
// group) a KongGroupMember holds. KongGroupMember carries no ID of its own.
func IdentityGroupMemberID(member kkComps.KongGroupMember) string {
	switch {
	case member.KongPrincipalEntityGroupMember != nil:
		return member.KongPrincipalEntityGroupMember.ID
	case member.KongGroupEntityGroupMember != nil:
		return member.KongGroupEntityGroupMember.ID
	default:
		return ""
	}
}

// IdentityGroupMemberType returns the deprecated Type of whichever union member
// (principal or group) a KongGroupMember holds. KongGroupMember carries no
// Type of its own; EntityType on the union members is the replacement, but
// Type is still populated on both and matches the pre-union shape kongctl
// already validates against.
func IdentityGroupMemberType(member kkComps.KongGroupMember) kkComps.KongGroupMembershipType {
	switch {
	case member.KongPrincipalEntityGroupMember != nil:
		return member.KongPrincipalEntityGroupMember.Type
	case member.KongGroupEntityGroupMember != nil:
		return member.KongGroupEntityGroupMember.Type
	default:
		return ""
	}
}

// IdentityGroupMemberDisplayName returns the DisplayName of whichever union
// member (principal or group) a KongGroupMember holds. KongGroupMember
// carries no DisplayName of its own.
func IdentityGroupMemberDisplayName(member kkComps.KongGroupMember) *string {
	switch {
	case member.KongPrincipalEntityGroupMember != nil:
		return member.KongPrincipalEntityGroupMember.DisplayName
	case member.KongGroupEntityGroupMember != nil:
		return member.KongGroupEntityGroupMember.DisplayName
	default:
		return nil
	}
}

// IdentityGroupMemberRequestType returns the deprecated Type of a group
// membership create request's Member. The SDK carries it as a pointer;
// kongctl always sets it, but treat an unset value as empty rather than
// panicking.
func IdentityGroupMemberRequestType(member kkComps.KongGroupMemberRequest) kkComps.KongGroupMembershipType {
	if member.Type == nil {
		return ""
	}
	return *member.Type
}

func validIdentityGroupMembership(value kkComps.KongGroupMembershipEntry) bool {
	memberType := IdentityGroupMemberType(value.Member)
	return util.IsValidUUID(value.ID) && util.IsValidUUID(IdentityGroupMemberID(value.Member)) && memberType.IsExact()
}

func ListIdentityGroupMemberships(ctx context.Context, api IdentityGroupMembershipsReader,
	directoryID, groupID string, pageSize int64,
) ([]kkComps.KongGroupMembershipEntry, error) {
	if api == nil {
		return nil, fmt.Errorf("identity group membership reader is not configured")
	}
	if !util.IsValidUUID(directoryID) || !util.IsValidUUID(groupID) {
		return nil, fmt.Errorf("directory and group IDs must be UUIDs")
	}
	if pageSize < 1 {
		pageSize = 100
	}
	request := kkOps.ListGroupMembershipRequest{
		DirectoryID: directoryID, GroupID: groupID, Page: &kkComps.CursorPageParameters{Size: &pageSize},
	}
	result := make([]kkComps.KongGroupMembershipEntry, 0)
	seen, members := make(map[string]bool), make(map[kkComps.KongGroupMembershipType]map[string]bool)
	var tracker pagination.CursorTracker
	for {
		response, err := api.ListGroupMembership(ctx, request)
		if err != nil {
			return nil, fmt.Errorf("failed to list identity group memberships: %w", err)
		}
		if response == nil {
			return nil, fmt.Errorf("missing identity group membership collection response")
		}
		var page identityGroupPage[kkComps.KongGroupMembershipEntry]
		if err := decodeIdentityGroupResponse(response.RawResponse, &page); err != nil {
			return nil, err
		}
		next, err := page.next()
		if err != nil {
			return nil, err
		}
		for _, value := range page.Data {
			if !validIdentityGroupMembership(value) || seen[value.ID] {
				return nil, fmt.Errorf("identity group membership collection contains an invalid or repeated entry")
			}
			memberType, memberID := IdentityGroupMemberType(value.Member), IdentityGroupMemberID(value.Member)
			if members[memberType] == nil {
				members[memberType] = make(map[string]bool)
			}
			if members[memberType][memberID] {
				return nil, fmt.Errorf("identity group membership collection repeats a member")
			}
			seen[value.ID], members[memberType][memberID] = true, true
			result = append(result, value)
		}
		cursor, err := tracker.Next(next)
		if err != nil {
			return nil, fmt.Errorf("cannot paginate identity group memberships: %w", err)
		}
		if cursor == "" {
			return result, nil
		}
		request.Page.After = &cursor
	}
}

func GetIdentityGroupMembership(ctx context.Context, api IdentityGroupMembershipsReader,
	directoryID, groupID, entryID string, pageSize int64,
) (*kkComps.KongGroupMembershipEntry, error) {
	if !util.IsValidUUID(entryID) {
		return nil, fmt.Errorf("group membership entry ID must be a UUID")
	}
	values, err := ListIdentityGroupMemberships(ctx, api, directoryID, groupID, pageSize)
	if err != nil {
		return nil, err
	}
	var match *kkComps.KongGroupMembershipEntry
	for _, value := range values {
		if value.ID == entryID {
			match = &value
			break
		}
	}
	if match == nil {
		return nil, fmt.Errorf("membership entry %s not found in the selected group", entryID)
	}
	response, err := api.GetGroupMembershipEntry(ctx, kkOps.GetGroupMembershipEntryRequest{
		DirectoryID: directoryID, GroupID: groupID, GroupMembershipID: entryID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get identity group membership: %w", err)
	}
	if response == nil || response.KongGroupMembershipEntry == nil {
		return nil, fmt.Errorf("missing identity group membership response")
	}
	value := response.KongGroupMembershipEntry
	if !validIdentityGroupMembership(*value) || value.ID != entryID ||
		IdentityGroupMemberID(value.Member) != IdentityGroupMemberID(match.Member) ||
		IdentityGroupMemberType(value.Member) != IdentityGroupMemberType(match.Member) {
		return nil, fmt.Errorf("identity group membership changed during lookup")
	}
	return value, nil
}
