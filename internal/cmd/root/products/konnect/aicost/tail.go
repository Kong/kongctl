package aicost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kong/kongctl/internal/cmd"
	cmdcommon "github.com/kong/kongctl/internal/cmd/common"
	jqoutput "github.com/kong/kongctl/internal/cmd/output/jq"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	declerrors "github.com/kong/kongctl/internal/declarative/errors"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/spf13/cobra"
)

const (
	defaultTailLines        = 10
	defaultTailPollInterval = 10 * time.Second
	tailPageLimit           = 10
)

type usageEventTailOptions struct {
	lines        int
	pageSize     int64
	pollInterval time.Duration
}

// NewTailCmd builds the AI branch of the tail command.
func NewTailCmd() *cobra.Command {
	ai := &cobra.Command{Use: "ai", Short: "Follow Konnect AI events"}
	cost := &cobra.Command{Use: "cost-management", Short: "Follow AI cost management events"}
	cmd.ConfigureRequiresSubcommand(ai)
	cmd.ConfigureRequiresSubcommand(cost)
	ai.AddCommand(cost)

	var options usageEventTailOptions
	command := &cobra.Command{
		Use:     usageEvents,
		Short:   "Follow AI usage events",
		Long:    "Print recent AI usage events oldest first, then poll for new events until interrupted.",
		Example: "  kongctl tail ai cost-management usage-events -n 10 -o jsonl",
		Args:    cobra.NoArgs,
		PreRun: func(c *cobra.Command, _ []string) {
			c.SetContext(
				context.WithValue(c.Context(), helpers.SDKAPIFactoryKey, common.GetSDKFactoryForVerb(verbs.Get)),
			)
		},
		RunE: func(c *cobra.Command, args []string) error {
			return runUsageEventsTail(cmd.BuildHelper(c, args), options)
		},
	}
	command.Flags().IntVarP(&options.lines, "lines", "n", defaultTailLines,
		"Maximum startup events to print. Use 0 to follow new events only.")
	command.Flags().DurationVar(&options.pollInterval, "poll-interval", defaultTailPollInterval,
		"Time to wait between scans for new events.")
	command.Flags().Int(common.RequestPageSizeFlagName, common.DefaultRequestPageSize,
		fmt.Sprintf("Maximum events requested per page (1–100).\n- Config path: [ %s ]", common.RequestPageSizeConfigPath),
	)
	cmdcommon.RestrictOutputFormats(command, cmdcommon.TEXT.String(), jsonLinesOutput)
	jqoutput.AddFlags(command.Flags())
	cost.AddCommand(command)
	return ai
}

func runUsageEventsTail(helper cmd.Helper, options usageEventTailOptions) error {
	if options.lines < 0 {
		return fmt.Errorf("--lines must be non-negative")
	}
	if options.pollInterval <= 0 {
		return fmt.Errorf("--poll-interval must be positive")
	}
	cfg, err := helper.GetConfig()
	if err != nil {
		return err
	}
	options.pageSize = int64(cfg.GetInt(common.RequestPageSizeConfigPath))
	if options.pageSize < 1 || options.pageSize > 100 {
		return fmt.Errorf("--page-size (%s) must be between 1 and 100", common.RequestPageSizeConfigPath)
	}
	format := strings.TrimSpace(cfg.GetString(cmdcommon.OutputConfigPath))
	if format == "" {
		format = cmdcommon.DefaultOutputFormat
	}
	settings, err := jqoutput.ResolveSettings(helper.GetCmd(), cfg)
	if err != nil {
		return err
	}
	streams := helper.GetStreams()
	write, err := usageEventTailWriter(streams.Out, format, settings)
	if err != nil {
		return err
	}
	logger, err := helper.GetLogger()
	if err != nil {
		return err
	}
	sdk, err := helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return err
	}
	return followUsageEvents(helper.GetContext(), state.NewAICostAPI(sdk), options, streams, write)
}

type usageEventIdentity struct {
	source string
	id     string
}

var errUsageEventTailOverlap = errors.New("reached the previous usage-event scan")

type usageEventScan struct {
	events    []state.AICostObject
	seen      map[usageEventIdentity]struct{}
	boundary  usageEventIdentity
	truncated bool
}

func eventIdentity(event state.AICostObject) usageEventIdentity {
	source, _ := event["source"].(string)
	return usageEventIdentity{source: source, id: event.GetID()}
}

func scanUsageEventTail(
	ctx context.Context, api *state.AICostAPI, pageSize int64, limit int, stopAt usageEventIdentity,
) (usageEventScan, error) {
	scan := usageEventScan{seen: make(map[usageEventIdentity]struct{})}
	truncated, err := api.StreamUsageEvents(ctx, pageSize, limit, tailPageLimit, func(event state.AICostObject) error {
		key := eventIdentity(event)
		if key.id == "" || key.source == "" {
			return fmt.Errorf("usage event is missing its source or id")
		}
		if _, exists := scan.seen[key]; !exists {
			scan.events = append(scan.events, event)
			scan.seen[key] = struct{}{}
			if int64(len(scan.events)) <= pageSize {
				scan.boundary = key
			}
		}
		if key == stopAt {
			return errUsageEventTailOverlap
		}
		return nil
	})
	scan.truncated = truncated
	if errors.Is(err, errUsageEventTailOverlap) {
		err = nil
	}
	return scan, err
}

func followUsageEvents(
	ctx context.Context,
	api *state.AICostAPI,
	options usageEventTailOptions,
	streams *iostreams.IOStreams,
	write func(state.AICostObject) error,
) error {
	var previous usageEventScan
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}

		limit := 0
		if previous.seen == nil {
			// Read an overlap for the first poll, even when startup output is disabled.
			limit = max(options.lines, int(options.pageSize))
		}
		scan, err := scanUsageEventTail(ctx, api, options.pageSize, limit, previous.boundary)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			if !retryUsageEventPoll(err) {
				return err
			}
			if _, err := fmt.Fprintf(streams.ErrOut, "Usage-event poll failed. Retrying in %s. %v\n",
				options.pollInterval, err); err != nil {
				return err
			}
			timer.Reset(options.pollInterval)
			continue
		}

		events := scan.events
		if previous.seen == nil {
			if scan.truncated && len(events) < options.lines {
				if _, err := fmt.Fprintf(streams.ErrOut, "Startup scan stopped after %d pages and found %d events.\n",
					tailPageLimit, len(events)); err != nil {
					return err
				}
			}
			events = events[:min(len(events), options.lines)]
		} else {
			overlap := false
			events = slices.DeleteFunc(events, func(event state.AICostObject) bool {
				_, known := previous.seen[eventIdentity(event)]
				overlap = overlap || known
				return known
			})
			if scan.truncated && !overlap {
				if _, err := fmt.Fprintf(streams.ErrOut, "Possible usage-event gap. No overlap after %d pages.\n",
					tailPageLimit); err != nil {
					return err
				}
			}
		}
		slices.Reverse(events)
		for _, event := range events {
			if err := write(event); err != nil {
				return err
			}
		}
		previous = usageEventScan{seen: scan.seen, boundary: scan.boundary}
		timer.Reset(options.pollInterval)
	}
}

func retryUsageEventPoll(err error) bool {
	status := declerrors.ExtractStatusCodeFromError(err)
	_, networkError := errors.AsType[net.Error](err)
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError || networkError
}

func usageEventTailWriter(
	out io.Writer,
	format string,
	settings jqoutput.Settings,
) (func(state.AICostObject) error, error) {
	switch format {
	case jsonLinesOutput:
		output := usageEventOutput{out: out, format: format}
		write, _, err := output.renderers(settings)
		return write, err
	case cmdcommon.TEXT.String():
		if jqoutput.HasFilter(settings) || settings.RawOutput {
			return nil, fmt.Errorf("usage-event tail requires --output jsonl with --jq or -r")
		}
		return func(event state.AICostObject) error {
			timestamp, _ := event["time"].(string)
			data, _ := event["data"].(map[string]any)
			details, _ := data["context"].(map[string]any)
			model, _ := details["model"].(string)
			cost, _ := data["reported_cost"].(map[string]any)
			value, _ := cost["value"].(string)
			currency, _ := cost["currency"].(string)
			_, err := fmt.Fprintf(out, "%s\t%q\t%s %s\n", timestamp, model, value, currency)
			return err
		}, nil
	default:
		return nil, fmt.Errorf("usage-event tail supports --output text or --output jsonl")
	}
}
