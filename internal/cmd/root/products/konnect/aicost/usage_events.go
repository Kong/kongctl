package aicost

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/kong/kongctl/internal/cmd"
	cmdcommon "github.com/kong/kongctl/internal/cmd/common"
	"github.com/kong/kongctl/internal/declarative/state"
	"sigs.k8s.io/yaml"
)

const (
	usageEventLimitFlag        = "limit"
	defaultUsageEventLimit     = 100
	defaultUsageEventPageLimit = 10
	jsonLinesOutput            = "jsonl"
)

func streamUsageEvents(helper cmd.Helper, api *state.AICostAPI, size int64, limit int, format string) error {
	pageLimit := 0
	if !helper.GetCmd().Flags().Changed(usageEventLimitFlag) {
		pageLimit = defaultUsageEventPageLimit
	}
	streams := helper.GetStreams()
	output := usageEventOutput{out: streams.Out, format: format}
	pageLimited, err := api.StreamUsageEvents(helper.GetContext(), size, limit, pageLimit, output.write)
	if err != nil {
		return err
	}
	if err := output.finish(); err != nil {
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
