package common

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"

	cmdpkg "github.com/kong/kongctl/internal/cmd"
	cmdCommon "github.com/kong/kongctl/internal/cmd/common"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/validator"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/segmentio/cli"
	"github.com/spf13/cobra"
)

const (
	NamespaceFlagName          = "namespace"
	OverwriteNamespaceFlagName = "overwrite-namespace"
)

type AdoptResult struct {
	ResourceType string `json:"resource_type"  yaml:"resource_type"`
	ID           string `json:"id"             yaml:"id"`
	Name         string `json:"name,omitempty" yaml:"name,omitempty"`
	Namespace    string `json:"namespace"      yaml:"namespace"`
}

type AdoptFlags struct {
	Namespace          string
	OverwriteNamespace bool
	DryRun             bool
}

type AdoptRunSetup struct {
	Helper     cmdpkg.Helper
	AdoptFlags AdoptFlags
	OutType    cmdCommon.OutputFormat
	Cfg        config.Hook
	SDK        helpers.SDKAPI
}

func AddAdoptFlags(cmd *cobra.Command) error {
	cmd.PersistentFlags().Bool("dry-run",
		false,
		"Validate adoption and show ownership metadata changes without writing resources")
	cmd.PersistentFlags().
		String(NamespaceFlagName, "", "Namespace ownership metadata to apply to the resource (required)")
	cmd.PersistentFlags().Bool(
		OverwriteNamespaceFlagName,
		false,
		"Overwrite existing namespace ownership metadata on the resource",
	)

	return nil
}

func ReadAdoptFlags(cmd *cobra.Command) (AdoptFlags, error) {
	var flags AdoptFlags

	namespaceFlag := cmd.Flag(NamespaceFlagName)
	if namespaceFlag == nil {
		return flags, fmt.Errorf("missing --%s flag", NamespaceFlagName)
	}
	flags.Namespace = namespaceFlag.Value.String()

	nsValidator := validator.NewNamespaceValidator()
	if err := nsValidator.ValidateNamespace(flags.Namespace); err != nil {
		return flags, &cmdpkg.ConfigurationError{Err: err}
	}

	if flag := cmd.Flag(OverwriteNamespaceFlagName); flag != nil {
		overwrite, err := strconv.ParseBool(flag.Value.String())
		if err != nil {
			return flags, fmt.Errorf("invalid --%s value: %w", OverwriteNamespaceFlagName, err)
		}
		flags.OverwriteNamespace = overwrite
	}

	if flag := cmd.Flag("dry-run"); flag != nil && flag.Value.String() == "true" {
		flags.DryRun = true
		cmd.SetContext(context.WithValue(EnsureContext(cmd.Context()),
			dryRunKey{},
			&AdoptionPreview{
				DryRun:  true,
				Changes: []AdoptionChange{},
			}))
	} else {
		cmd.SetContext(context.WithValue(EnsureContext(cmd.Context()), dryRunKey{}, false))
	}
	return flags, nil
}

// NamespaceFromLabels returns the response namespace when present, or the fallback.
func NamespaceFromLabels(responseLabels map[string]string, fallback string) string {
	if value := responseLabels[labels.NamespaceKey]; value != "" {
		return value
	}
	return fallback
}

func PointerLabelMap(existing map[string]string, namespace string) map[string]*string {
	result := make(map[string]*string, len(existing))
	for k, v := range existing {
		result[k] = &v
	}
	result[labels.NamespaceKey] = &namespace

	return result
}

func SetupAdoptRun(cobraCmd *cobra.Command, args []string) (AdoptRunSetup, error) {
	setup := AdoptRunSetup{
		Helper: cmdpkg.BuildHelper(cobraCmd, args),
	}

	adoptFlags, err := ReadAdoptFlags(cobraCmd)
	if err != nil {
		return setup, err
	}
	setup.AdoptFlags = adoptFlags

	outType, err := setup.Helper.GetOutputFormat()
	if err != nil {
		return setup, err
	}
	setup.OutType = outType

	cfg, err := setup.Helper.GetConfig()
	if err != nil {
		return setup, err
	}
	setup.Cfg = cfg

	logger, err := setup.Helper.GetLogger()
	if err != nil {
		return setup, err
	}

	sdk, err := setup.Helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return setup, err
	}
	setup.SDK = sdk

	return setup, nil
}

func PrintAdoptResult(
	helper cmdpkg.Helper,
	outType cmdCommon.OutputFormat,
	result *AdoptResult,
	resourceDisplayName string,
) error {
	if handled, err := PrintDryRun(helper, outType); handled {
		return err
	}
	streams := helper.GetStreams()
	if outType == cmdCommon.TEXT {
		name := result.Name
		if name == "" {
			name = result.ID
		}
		fmt.Fprintf(streams.Out, "Adopted %s %q (%s) into namespace %q\n",
			resourceDisplayName, name, result.ID, result.Namespace)
		return nil
	}

	printer, err := cli.Format(outType.String(), streams.Out)
	if err != nil {
		return err
	}
	defer printer.Flush()
	printer.Print(result)
	return nil
}

func StringLabelMap(existing map[string]string, namespace string) map[string]string {
	cloned := make(map[string]string, len(existing))
	maps.Copy(cloned, existing)
	cloned[labels.NamespaceKey] = namespace
	return cloned
}

func EnsureContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// PrintAdoptionOutcome retains a confirmed receipt when exporting it failed.
func PrintAdoptionOutcome(helper cmdpkg.Helper, outType cmdCommon.OutputFormat,
	result *AdoptResult, adoptionErr error, description string,
) error {
	if result == nil {
		return adoptionErr
	}
	return errors.Join(adoptionErr, PrintAdoptResult(helper, outType, result, description))
}
