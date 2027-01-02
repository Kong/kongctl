package util

import (
	"fmt"
	"strings"
)

// ValidateWorkspaceName permits an empty name for callers with an implicit default.
func ValidateWorkspaceName(value string) error {
	if value != strings.TrimSpace(value) {
		return fmt.Errorf("workspace must not contain leading or trailing whitespace")
	}
	return nil
}
