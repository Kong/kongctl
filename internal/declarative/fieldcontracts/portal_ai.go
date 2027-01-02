package fieldcontracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

const PortalMCPUnsupported = "ai.features.mcp_server is not supported declaratively; " +
	"Portal MCP requires separate Connected Apps configuration"

const (
	portalAIEnabled  = "enabled"
	portalAIFeatures = "features"
	portalAISearch   = "ai_search"
	portalMCPServer  = "mcp_server"
)

// PortalAIFields exposes only the AI settings managed by declarative configuration.
func PortalAIFields(ai *kkComps.AISettings) map[string]any {
	if ai == nil {
		return nil
	}
	fields := make(map[string]any)
	if ai.Enabled != nil {
		fields[portalAIEnabled] = *ai.Enabled
	}
	search := make(map[string]any)
	if ai.Features.AiSearch.Enabled != nil {
		search[portalAIEnabled] = *ai.Features.AiSearch.Enabled
	}
	fields[portalAIFeatures] = map[string]any{portalAISearch: search}
	return fields
}

// DecodePortalAI rejects unsupported fields before SDK defaults can hide presence.
func DecodePortalAI(data []byte) (*kkComps.AISettings, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode portal ai: %w", err)
	}
	var features map[string]json.RawMessage
	if err := json.Unmarshal(raw[portalAIFeatures], &features); err != nil {
		return nil, fmt.Errorf("ai.features is required and must be an object")
	}
	if _, present := features[portalMCPServer]; present {
		return nil, errors.New(PortalMCPUnsupported)
	}
	var search map[string]json.RawMessage
	if err := json.Unmarshal(features[portalAISearch], &search); err != nil {
		return nil, fmt.Errorf("ai.features.ai_search is required and must be an object")
	}
	for _, object := range []struct {
		path    string
		fields  map[string]json.RawMessage
		allowed []string
	}{
		{"ai", raw, []string{portalAIEnabled, portalAIFeatures}},
		{"ai.features", features, []string{portalAISearch}},
		{"ai.features.ai_search", search, []string{portalAIEnabled}},
	} {
		for key := range object.fields {
			if !slices.Contains(object.allowed, key) {
				return nil, fmt.Errorf("%s contains unsupported field %q", object.path, key)
			}
		}
	}
	for _, field := range []struct {
		name string
		raw  json.RawMessage
	}{
		{"ai.enabled", raw[portalAIEnabled]}, {"ai.features.ai_search.enabled", search[portalAIEnabled]},
	} {
		var value bool
		if len(field.raw) == 0 || bytes.Equal(bytes.TrimSpace(field.raw), []byte("null")) ||
			json.Unmarshal(field.raw, &value) != nil {
			return nil, fmt.Errorf("%s is required and must be a boolean", field.name)
		}
	}
	var ai kkComps.AISettings
	if err := json.Unmarshal(data, &ai); err != nil {
		return nil, fmt.Errorf("decode portal ai: %w", err)
	}
	if err := ValidatePortalAIDeclaration(&ai); err != nil {
		return nil, err
	}
	return &ai, nil
}

func ValidatePortalAIDeclaration(ai *kkComps.AISettings) error {
	if ai == nil {
		return nil
	}
	if ai.Features.McpServer.Enabled != nil || ai.Features.McpServer.WriteOperationsEnabled != nil {
		return errors.New(PortalMCPUnsupported)
	}
	if ai.Enabled == nil || ai.Features.AiSearch.Enabled == nil {
		return fmt.Errorf("ai.enabled and ai.features.ai_search.enabled are required")
	}
	if !*ai.Enabled && *ai.Features.AiSearch.Enabled {
		return fmt.Errorf("ai.features.ai_search.enabled must be false when ai.enabled is false")
	}
	return nil
}

// ValidatePortalAITransition prevents the global toggle from resetting unmanaged MCP settings.
func ValidatePortalAITransition(desired *kkComps.AISettings, current kkComps.AISettings) error {
	if desired == nil || desired.Enabled == nil || *desired.Enabled {
		return nil
	}
	mcp := current.Features.McpServer
	if mcp.Enabled == nil || mcp.WriteOperationsEnabled == nil {
		return fmt.Errorf("cannot disable ai: current MCP settings are unknown")
	}
	if *mcp.Enabled || *mcp.WriteOperationsEnabled {
		return fmt.Errorf("cannot disable ai while MCP settings are enabled; ai.features.mcp_server is unmanaged")
	}
	return nil
}

func supportedPortalAI(ai kkComps.AISettings) *kkComps.AISettings {
	if ai.Enabled == nil || ai.Features.AiSearch.Enabled == nil {
		return nil
	}
	return &kkComps.AISettings{
		Enabled:  ai.Enabled,
		Features: kkComps.AISettingsFeatures{AiSearch: ai.Features.AiSearch},
	}
}
