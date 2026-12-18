package common

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// BaseOutputFormats are the --output values accepted by every command.
var BaseOutputFormats = []string{"json", "yaml", "text"}

const restrictedOutputFormatsAnnotation = "kongctl.output.restricted-formats"

// RestrictOutputFormats sets the formats for cmd only.
func RestrictOutputFormats(cmd *cobra.Command, formats ...string) {
	if cmd == nil || len(formats) == 0 {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[restrictedOutputFormatsAnnotation] = strings.Join(formats, ",")
}

// AllowExtraOutputFormats marks cobraCmd as accepting these additional
// --output values beyond the base set. Values are stored as a comma-separated
// list in the command's Annotations under ExtraOutputFormatsAnnotation and
// are merged with any previously-declared extras.
func AllowExtraOutputFormats(cmd *cobra.Command, formats ...string) {
	allowOutputFormats(cmd, ExtraOutputFormatsAnnotation, formats...)
}

// AllowLocalExtraOutputFormats marks cobraCmd as accepting additional --output
// values without making them available to descendant commands.
func AllowLocalExtraOutputFormats(cmd *cobra.Command, formats ...string) {
	allowOutputFormats(cmd, LocalExtraOutputFormatsAnnotation, formats...)
}

func allowOutputFormats(cmd *cobra.Command, annotation string, formats ...string) {
	if cmd == nil || len(formats) == 0 {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	seen := map[string]struct{}{}
	merged := []string{}
	if existing := cmd.Annotations[annotation]; existing != "" {
		for v := range strings.SplitSeq(existing, ",") {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				merged = append(merged, v)
			}
		}
	}
	for _, v := range formats {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			merged = append(merged, v)
		}
	}
	cmd.Annotations[annotation] = strings.Join(merged, ",")
}

// SkipOutputFormatValidation marks cmd (and its descendants) as opting out
// of root-level --output validation. Use this for commands that do their own
// flag handling (e.g. plan, scaffold) so they can surface command-specific
// error messages instead of the generic "invalid value" error.
func SkipOutputFormatValidation(cmd *cobra.Command) {
	if cmd == nil {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[SkipOutputFormatValidationAnnotation] = "true"
}

// IsOutputFormatValidationSkipped reports whether cmd or any of its ancestors
// has opted out of root-level --output validation.
func IsOutputFormatValidationSkipped(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Annotations[SkipOutputFormatValidationAnnotation] == "true" {
			return true
		}
	}
	return false
}

// HideInheritedFlags marks inherited flag names that should not appear in
// cmd's help text.
func HideInheritedFlags(cmd *cobra.Command, names ...string) {
	if cmd == nil || len(names) == 0 {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	seen := map[string]struct{}{}
	merged := []string{}
	if existing := cmd.Annotations[HiddenInheritedFlagsAnnotation]; existing != "" {
		for name := range strings.SplitSeq(existing, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				merged = append(merged, name)
			}
		}
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			merged = append(merged, name)
		}
	}
	cmd.Annotations[HiddenInheritedFlagsAnnotation] = strings.Join(merged, ",")
}

// HiddenInheritedFlags returns inherited flag names hidden by cmd or any of
// its ancestors.
func HiddenInheritedFlags(cmd *cobra.Command) map[string]struct{} {
	hidden := map[string]struct{}{}
	for c := cmd; c != nil; c = c.Parent() {
		names := strings.TrimSpace(c.Annotations[HiddenInheritedFlagsAnnotation])
		if names == "" {
			continue
		}
		for name := range strings.SplitSeq(names, ",") {
			name = strings.TrimSpace(name)
			if name != "" {
				hidden[name] = struct{}{}
			}
		}
	}
	return hidden
}

// AllowedOutputFormats returns the full list of --output values accepted by
// cmd. A local restriction takes precedence. Other commands accept the base
// set and any extras declared on the command or its ancestors.
func AllowedOutputFormats(cmd *cobra.Command) []string {
	if cmd != nil {
		if formats := cmd.Annotations[restrictedOutputFormatsAnnotation]; formats != "" {
			return strings.Split(formats, ",")
		}
	}
	allowed := slices.Clone(BaseOutputFormats)
	seen := map[string]struct{}{}
	for _, v := range allowed {
		seen[v] = struct{}{}
	}
	for c := cmd; c != nil; c = c.Parent() {
		extraSets := []string{c.Annotations[ExtraOutputFormatsAnnotation]}
		if c == cmd {
			extraSets = append(extraSets, c.Annotations[LocalExtraOutputFormatsAnnotation])
		}
		for _, extras := range extraSets {
			for v := range strings.SplitSeq(extras, ",") {
				v = strings.TrimSpace(v)
				if v == "" {
					continue
				}
				if _, dup := seen[v]; dup {
					continue
				}
				seen[v] = struct{}{}
				allowed = append(allowed, v)
			}
		}
	}
	return allowed
}

// ValidateOutputFormat returns nil if value is in the base set or in the
// extras declared on cmd or one of its ancestors. Commands that have opted
// out via SkipOutputFormatValidation are always considered valid here.
func ValidateOutputFormat(cmd *cobra.Command, value string) error {
	if IsOutputFormatValidationSkipped(cmd) {
		return nil
	}
	allowed := AllowedOutputFormats(cmd)
	if slices.Contains(allowed, value) {
		return nil
	}
	return fmt.Errorf("invalid value %q for --%s, must be one of %v",
		value, OutputFlagName, allowed)
}
