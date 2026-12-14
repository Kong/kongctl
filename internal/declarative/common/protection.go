package common

import (
	"fmt"

	"github.com/kong/kongctl/internal/declarative/planner"
)

// ValidateResourceProtection validates that protected resources are not being modified inappropriately
func ValidateResourceProtection(
	resourceType, resourceName string, isProtected bool,
	change planner.PlannedChange, isProtectionChange bool,
) error {
	// Block protected resources unless it's a protection change
	if isProtected && !isProtectionChange &&
		(change.Action == planner.ActionUpdate || change.Action == planner.ActionDelete) {
		return fmt.Errorf("resource '%s' (%s) is protected and cannot be %s",
			resourceName, resourceType, ActionToVerb(change.Action))
	}
	return nil
}

// IsProtectionChange checks if the change is specifically updating the protection status
func IsProtectionChange(protection any) bool {
	switch p := protection.(type) {
	case planner.ProtectionChange:
		return true
	case map[string]any:
		// From JSON deserialization
		if _, hasOld := p["old"].(bool); hasOld {
			if _, hasNew := p["new"].(bool); hasNew {
				return true
			}
		}
	}
	return false
}

// TargetProtectedValue returns the desired protection status, defaulting to false.
func TargetProtectedValue(protection any) bool {
	switch p := protection.(type) {
	case bool:
		return p
	case planner.ProtectionChange:
		return p.New
	case map[string]any:
		protected, _ := p["new"].(bool)
		return protected
	default:
		return false
	}
}

// ActionToVerb converts an ActionType to a past-tense verb for error messages
func ActionToVerb(action planner.ActionType) string {
	switch action {
	case planner.ActionCreate:
		return "created"
	case planner.ActionUpdate:
		return "updated"
	case planner.ActionDelete:
		return "deleted"
	case planner.ActionExternalTool:
		return "executed"
	default:
		return string(action)
	}
}
