package aicost

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/kong/kongctl/internal/cmd"
	cmdcommon "github.com/kong/kongctl/internal/cmd/common"
	jqoutput "github.com/kong/kongctl/internal/cmd/output/jq"
	"github.com/kong/kongctl/internal/declarative/state"
	"sigs.k8s.io/yaml"
)

const (
	usageEventLimitFlag        = "limit"
	defaultUsageEventLimit     = 100
	defaultUsageEventPageLimit = 10
	jsonLinesOutput            = "jsonl"
)

func streamUsageEvents(
	helper cmd.Helper,
	api *state.AICostAPI,
	size int64,
	limit int,
	format string,
	settings jqoutput.Settings,
) error {
	pageLimit := 0
	if !helper.GetCmd().Flags().Changed(usageEventLimitFlag) {
		pageLimit = defaultUsageEventPageLimit
	}
	streams := helper.GetStreams()
	output := usageEventOutput{out: streams.Out, format: format}
	emit, finish, err := output.renderers(settings)
	if err != nil {
		return err
	}
	pageLimited, err := api.StreamUsageEvents(helper.GetContext(), size, limit, pageLimit, emit)
	if err != nil {
		return err
	}
	if err := finish(); err != nil {
		return err
	}
	if pageLimited {
		_, err := fmt.Fprintf(
			streams.ErrOut,
			"Stopped after %d pages. Set --limit to request more events or use --limit 0 for full history.\n",
			pageLimit,
		)
		return err
	}
	return nil
}

type usageEventOutput struct {
	out    io.Writer
	format string
	wrote  bool
}

func (o *usageEventOutput) renderers(settings jqoutput.Settings) (func(state.AICostObject) error, func() error, error) {
	if o.format == jsonLinesOutput {
		if !jqoutput.HasFilter(settings) {
			return o.write, o.finish, jqoutput.ValidateOutputFormat(cmdcommon.JSON, settings)
		}
		writeFiltered, err := jqoutput.NewJSONLinesFilter(settings, o.out)
		if err != nil {
			return nil, nil, err
		}
		return func(event state.AICostObject) error {
			data, err := json.Marshal(event)
			if err != nil {
				return err
			}
			return writeFiltered(data)
		}, o.finish, nil
	}

	format, err := cmdcommon.OutputFormatStringToIota(o.format)
	if err != nil {
		return nil, nil, err
	}
	if err := jqoutput.ValidateOutputFormat(format, settings); err != nil {
		return nil, nil, err
	}
	if !jqoutput.HasFilter(settings) {
		return o.write, o.finish, nil
	}
	if err := jqoutput.ValidateFilter(settings); err != nil {
		return nil, nil, err
	}

	var events []state.AICostObject
	emit := func(event state.AICostObject) error {
		events = append(events, event)
		return nil
	}
	finish := func() error {
		result, handled, err := jqoutput.ApplyToRaw(events, format, settings, o.out)
		if err != nil || handled {
			return err
		}
		encoder := json.NewEncoder(o.out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	return emit, finish, nil
}

func (o *usageEventOutput) write(event state.AICostObject) error {
	var err error
	switch o.format {
	case jsonLinesOutput:
		err = json.NewEncoder(o.out).Encode(event)
	case cmdcommon.JSON.String():
		var data []byte
		data, err = json.Marshal(event)
		if err != nil {
			return err
		}
		prefix := "[\n"
		if o.wrote {
			prefix = ",\n"
		}
		_, err = fmt.Fprintf(o.out, "%s%s", prefix, data)
	default: // Text output for usage events is a YAML sequence.
		var data []byte
		data, err = yaml.Marshal([]state.AICostObject{event})
		if err != nil {
			return err
		}
		_, err = o.out.Write(data)
	}
	o.wrote = true
	return err
}

func (o *usageEventOutput) finish() error {
	if o.format == jsonLinesOutput {
		return nil
	}
	if !o.wrote {
		_, err := io.WriteString(o.out, "[]\n")
		return err
	}
	if o.format == cmdcommon.JSON.String() {
		_, err := io.WriteString(o.out, "\n]\n")
		return err
	}
	return nil
}
