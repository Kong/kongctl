package planner

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkErrors "github.com/Kong/sdk-konnect-go/models/sdkerrors"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
)

// Portal Customization planning

func (p *Planner) planPortalCustomizationsChanges(
	ctx context.Context, plannerCtx *Config, parentNamespace string,
	desired []resources.PortalCustomizationResource, plan *Plan,
) error { //nolint:unparam // Will return errors in future enhancements
	// Get existing portals to check current customization
	// Use planner context to get namespace filter for API calls
	namespace := plannerCtx.Namespace
	namespaceFilter := []string{namespace}
	existingPortals, _ := p.listManagedPortals(ctx, namespaceFilter)
	portalNameToID := make(map[string]string)
	for _, portal := range existingPortals {
		portalNameToID[portal.Name] = portal.ID
	}

	// For each desired customization
	for _, desiredCustomization := range desired {
		if plan.HasChange(ResourceTypePortalCustomization, desiredCustomization.GetRef()) {
			continue
		}
		// Find the portal ID
		var portalID string
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == desiredCustomization.Portal {
				portalName = portal.Name
				portalID = portalNameToID[portalName]
				break
			}
		}

		// If portal exists, fetch current customization and compare
		if portalID != "" {
			current, err := p.client.GetPortalCustomization(ctx, portalID)
			if err != nil {
				// If portal customization API is not configured, skip processing
				if state.IsAPIClientError(err) {
					continue
				}
				// If we can't fetch current state, plan the update anyway
				p.planPortalCustomizationUpdate(parentNamespace, desiredCustomization, portalName, portalID, plan)
				continue
			}

			// Compare and only update if needed
			needsUpdate, updateFields, changedFields := p.shouldUpdatePortalCustomization(current, desiredCustomization)
			if needsUpdate {
				p.planPortalCustomizationUpdateWithFields(
					parentNamespace,
					desiredCustomization,
					portalName,
					portalID,
					updateFields,
					changedFields,
					plan,
				)
			}
		} else {
			// Portal doesn't exist yet, plan the update for after portal creation
			p.planPortalCustomizationUpdate(parentNamespace, desiredCustomization, portalName, "", plan)
		}
	}

	return nil
}

// Portal Auth Settings planning (singleton)

func (p *Planner) planPortalAuthSettingsChanges(
	ctx context.Context, plannerCtx *Config, parentNamespace string,
	desired []resources.PortalAuthSettingsResource, plan *Plan,
) error {
	namespace := plannerCtx.Namespace
	existingPortals, _ := p.listManagedPortals(ctx, []string{namespace})
	portalNameToID := make(map[string]string)
	for _, portal := range existingPortals {
		portalNameToID[portal.Name] = portal.ID
	}

	for _, desiredSettings := range desired {
		if plan.HasChange(ResourceTypePortalAuthSettings, desiredSettings.GetRef()) {
			continue
		}

		var portalName, portalID string
		for _, portal := range p.desiredPortals {
			if portal.Ref == desiredSettings.Portal {
				portalName = portal.Name
				portalID = portalNameToID[portalName]
				break
			}
		}

		if portalID == "" {
			p.planPortalAuthSettingsUpdate(parentNamespace, desiredSettings, portalName, "", plan)
			continue
		}

		current, err := p.client.GetPortalAuthSettings(ctx, portalID)
		if err != nil {
			return fmt.Errorf("failed to fetch portal auth settings for portal_ref %s: %w",
				desiredSettings.Portal, err)
		}

		needsUpdate, updateFields, changedFields := p.shouldUpdatePortalAuthSettings(current, desiredSettings)
		if needsUpdate {
			p.planPortalAuthSettingsUpdateWithFields(
				parentNamespace, desiredSettings, portalName, portalID, updateFields, changedFields, plan,
			)
		}
	}

	return nil
}

func (p *Planner) planPortalAuthSettingsUpdate(
	parentNamespace string, settings resources.PortalAuthSettingsResource, portalName string, portalID string,
	plan *Plan,
) {
	fields := p.buildAllPortalAuthSettingsFields(settings)
	p.planPortalAuthSettingsUpdateWithFields(parentNamespace, settings, portalName, portalID, fields, nil, plan)
}

func (p *Planner) planPortalAuthSettingsUpdateWithFields(
	parentNamespace string, settings resources.PortalAuthSettingsResource, portalName string, portalID string,
	fields map[string]any, changedFields map[string]FieldChange, plan *Plan,
) {
	if len(fields) == 0 {
		return
	}

	var dependencies []string
	if settings.Portal != "" {
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == settings.Portal {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}
	if value, ok := fields[FieldIDPMappingEnabled].(bool); ok && value {
		dependencies = append(dependencies, findEnabledPortalIdentityProviderDependencies(plan, settings.Portal)...)
	}
	dependencies = compactStrings(dependencies)

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalAuthSettings, settings.Ref),
		ResourceType:  ResourceTypePortalAuthSettings,
		ResourceRef:   settings.Ref,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     dependencies,
		Namespace:     parentNamespace,
	}

	if settings.Portal != "" {
		lookupName := portalName
		if lookupName == "" {
			lookupName = settings.Portal
		}
		change.Parent = &ParentInfo{Ref: settings.Portal, ID: portalID}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref:          settings.Portal,
				LookupFields: map[string]string{FieldName: lookupName},
			},
		}
	}

	p.logger.Debug(
		"Enqueuing portal auth settings update",
		"portal_ref", settings.Portal,
		"settings_ref", settings.Ref,
		"fields", fields,
	)
	plan.AddChange(change)
}

func (p *Planner) shouldUpdatePortalAuthSettings(
	current *kkComps.PortalAuthenticationSettingsResponse,
	desired resources.PortalAuthSettingsResource,
) (bool, map[string]any, map[string]FieldChange) {
	updates := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	if desired.BasicAuthEnabled != nil && !p.compareBoolToPtr(current.BasicAuthEnabled, desired.BasicAuthEnabled) {
		updates[FieldBasicAuthEnabled] = *desired.BasicAuthEnabled
		changedFields[FieldBasicAuthEnabled] = FieldChange{
			Old: current.BasicAuthEnabled,
			New: *desired.BasicAuthEnabled,
		}
	}

	if desired.KonnectMappingEnabled != nil &&
		!p.compareBoolToPtr(current.KonnectMappingEnabled, desired.KonnectMappingEnabled) {
		updates[FieldKonnectMappingEnabled] = *desired.KonnectMappingEnabled
		changedFields[FieldKonnectMappingEnabled] = FieldChange{
			Old: current.KonnectMappingEnabled,
			New: *desired.KonnectMappingEnabled,
		}
	}

	if desired.IdpMappingEnabled != nil && !p.comparePtrBools(current.IdpMappingEnabled, desired.IdpMappingEnabled) {
		updates[FieldIDPMappingEnabled] = *desired.IdpMappingEnabled
		changedFields[FieldIDPMappingEnabled] = FieldChange{
			Old: current.IdpMappingEnabled,
			New: *desired.IdpMappingEnabled,
		}
	}

	return len(updates) > 0, updates, changedFields
}

func (p *Planner) buildAllPortalAuthSettingsFields(settings resources.PortalAuthSettingsResource) map[string]any {
	fields := make(map[string]any)

	if settings.BasicAuthEnabled != nil {
		fields[FieldBasicAuthEnabled] = *settings.BasicAuthEnabled
	}
	if settings.KonnectMappingEnabled != nil {
		fields[FieldKonnectMappingEnabled] = *settings.KonnectMappingEnabled
	}
	if settings.IdpMappingEnabled != nil {
		fields[FieldIDPMappingEnabled] = *settings.IdpMappingEnabled
	}

	return fields
}

// Portal IP allow list planning (singleton per portal)

func (p *Planner) planPortalIPAllowListsChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalIPAllowListResource,
	plan *Plan,
) error {
	var desiredAllowList *resources.PortalIPAllowListResource
	for i := range desired {
		if plan.HasChange(ResourceTypePortalIPAllowList, desired[i].GetRef()) {
			continue
		}
		desiredAllowList = &desired[i]
		break
	}

	portalName := p.findPortalName(portalRef)
	identifier := portalIPAllowListPortalIdentifier(portalRef, portalID)
	if desiredAllowList != nil {
		if err := p.client.ValidatePortalIPAllowListAPI(); err != nil {
			return fmt.Errorf(
				"cannot manage portal IP allow list %q for portal %q: %w",
				desiredAllowList.GetRef(),
				identifier,
				err,
			)
		}
	}

	if portalID == "" {
		if desiredAllowList != nil {
			p.planPortalIPAllowListCreate(parentNamespace, *desiredAllowList, portalID, portalRef, portalName, plan)
		}
		return nil
	}

	currentEntries, err := p.client.ListPortalIPAllowLists(ctx, portalID)
	if err != nil {
		var apiErr *state.APIClientError
		if errors.As(err, &apiErr) && apiErr.ClientType == "portal IP allow list API" {
			if plan.Metadata.Mode == PlanModeSync {
				plan.AddWarning(
					"",
					fmt.Sprintf(
						"unable to inspect portal IP allow list for portal %q; skipping IP allow-list sync: %v",
						identifier,
						err,
					),
				)
			}
			if desiredAllowList != nil {
				return fmt.Errorf("cannot manage portal IP allow list %q for portal %q: %w",
					desiredAllowList.GetRef(), identifier, err)
			}
			return nil
		}

		return fmt.Errorf("failed to list portal IP allow lists for portal %q: %w", identifier, err)
	}

	if desiredAllowList == nil {
		if plan.Metadata.Mode == PlanModeSync {
			for i := range currentEntries {
				p.planPortalIPAllowListDelete(
					parentNamespace,
					portalRef,
					portalID,
					portalName,
					&currentEntries[i],
					"",
					plan,
				)
			}
		}
		return nil
	}

	if len(currentEntries) == 0 {
		p.planPortalIPAllowListCreate(parentNamespace, *desiredAllowList, portalID, portalRef, portalName, plan)
		return nil
	}

	selectedIndex := 0
	for i := range currentEntries {
		if portalIPAllowListEntriesEqual(currentEntries[i].AllowedIPs, desiredAllowList.AllowedIPs) {
			selectedIndex = i
			break
		}
	}

	selected := currentEntries[selectedIndex]
	if !portalIPAllowListEntriesEqual(selected.AllowedIPs, desiredAllowList.AllowedIPs) {
		p.planPortalIPAllowListUpdate(
			parentNamespace,
			&selected,
			*desiredAllowList,
			portalID,
			portalRef,
			portalName,
			plan,
		)
	}

	if plan.Metadata.Mode == PlanModeSync {
		for i := range currentEntries {
			if i == selectedIndex {
				continue
			}
			p.planPortalIPAllowListDelete(
				parentNamespace,
				portalRef,
				portalID,
				portalName,
				&currentEntries[i],
				"",
				plan,
			)
		}
	}

	return nil
}

func (p *Planner) planPortalIPAllowListCreate(
	parentNamespace string,
	allowList resources.PortalIPAllowListResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) {
	fields := portalIPAllowListFields(allowList)
	deps := p.portalChildDependencies(plan, allowList.Portal)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalIPAllowList, allowList.Ref),
		ResourceType: ResourceTypePortalIPAllowList,
		ResourceRef:  allowList.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    uniqueStrings(deps),
		Namespace:    parentNamespace,
		ResourceMonikers: map[string]string{
			FieldAllowedIPs: strings.Join(fields[FieldAllowedIPs].([]string), ","),
		},
	}

	p.setPortalIPAllowListReferences(&change, allowList.Portal, portalID, portalRef, portalName)

	p.logger.Debug(
		"Enqueuing portal IP allow list create",
		"portal_ref", allowList.Portal,
		"allow_list_ref", allowList.Ref,
		"fields", fields,
	)
	plan.AddChange(change)
}

func (p *Planner) planPortalIPAllowListUpdate(
	parentNamespace string,
	current *state.PortalIPAllowList,
	allowList resources.PortalIPAllowListResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) string {
	fields := portalIPAllowListFields(allowList)
	changedFields := map[string]FieldChange{
		FieldAllowedIPs: {
			Old: normalizedPortalIPAllowListValues(current.AllowedIPs),
			New: fields[FieldAllowedIPs],
		},
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalIPAllowList, allowList.Ref),
		ResourceType:  ResourceTypePortalIPAllowList,
		ResourceRef:   allowList.Ref,
		ResourceID:    current.ID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     uniqueStrings(p.portalChildDependencies(plan, allowList.Portal)),
		Namespace:     parentNamespace,
		ResourceMonikers: map[string]string{
			FieldAllowedIPs: strings.Join(fields[FieldAllowedIPs].([]string), ","),
		},
	}

	p.setPortalIPAllowListReferences(&change, allowList.Portal, portalID, portalRef, portalName)

	p.logger.Debug(
		"Enqueuing portal IP allow list update",
		"portal_ref", allowList.Portal,
		"allow_list_ref", allowList.Ref,
		"allow_list_id", current.ID,
		"fields", fields,
	)
	plan.AddChange(change)
	return change.ID
}

func (p *Planner) planPortalIPAllowListDelete(
	parentNamespace string,
	portalRef string,
	portalID string,
	portalName string,
	current *state.PortalIPAllowList,
	allowListRef string,
	plan *Plan,
) {
	ref := allowListRef
	if ref == "" {
		ref = portalIPAllowListDeleteRef(portalRef, portalID, current.ID)
	}

	fields := map[string]any{
		FieldAllowedIPs: normalizedPortalIPAllowListValues(current.AllowedIPs),
	}
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalIPAllowList, ref),
		ResourceType: ResourceTypePortalIPAllowList,
		ResourceRef:  ref,
		ResourceID:   current.ID,
		Action:       ActionDelete,
		Fields:       fields,
		DependsOn:    uniqueStrings(p.portalChildDependencies(plan, portalRef)),
		Namespace:    parentNamespace,
		ResourceMonikers: map[string]string{
			FieldAllowedIPs: strings.Join(fields[FieldAllowedIPs].([]string), ","),
		},
	}

	p.setPortalIPAllowListReferences(&change, portalRef, portalID, portalRef, portalName)

	p.logger.Debug(
		"Enqueuing portal IP allow list delete",
		"portal_ref", portalRef,
		"allow_list_ref", ref,
		"allow_list_id", current.ID,
	)
	plan.AddChange(change)
}

func (p *Planner) setPortalIPAllowListReferences(
	change *PlannedChange,
	allowListPortalRef string,
	portalID string,
	portalRef string,
	portalName string,
) {
	ref := allowListPortalRef
	if ref == "" {
		ref = portalRef
	}
	if ref == "" && portalID == "" {
		return
	}

	change.Parent = &ParentInfo{Ref: ref, ID: portalID}

	refInfo := ReferenceInfo{
		Ref: ref,
		ID:  portalID,
	}
	if portalName != "" {
		refInfo.LookupFields = map[string]string{FieldName: portalName}
	}
	change.References = map[string]ReferenceInfo{
		FieldPortalID: refInfo,
	}
}

func portalIPAllowListFields(allowList resources.PortalIPAllowListResource) map[string]any {
	return map[string]any{
		FieldAllowedIPs: normalizedPortalIPAllowListValues(allowList.AllowedIPs),
	}
}

func portalIPAllowListEntriesEqual(current []string, desired []string) bool {
	return slices.Equal(normalizedPortalIPAllowListValues(current), normalizedPortalIPAllowListValues(desired))
}

func normalizedPortalIPAllowListValues(values []string) []string {
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			normalized = append(normalized, trimmed)
		}
	}
	slices.Sort(normalized)
	return normalized
}

func portalIPAllowListDeleteRef(portalRef string, portalID string, entryID string) string {
	prefix := portalRef
	if prefix == "" {
		prefix = portalID
	}
	if prefix == "" {
		prefix = string(resources.ResourceTypePortal)
	}
	return fmt.Sprintf("%s__ip_allow_list__%s", prefix, entryID)
}

func portalIPAllowListPortalIdentifier(portalRef string, portalID string) string {
	if portalRef != "" {
		return portalRef
	}
	if portalID != "" {
		return portalID
	}
	return "unknown"
}

// Portal Integrations planning (singleton)

func (p *Planner) planPortalIntegrationsChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalIntegrationResource,
	plan *Plan,
) error {
	var desiredIntegration *resources.PortalIntegrationResource
	for i := range desired {
		if plan.HasChange(ResourceTypePortalIntegration, desired[i].GetRef()) {
			continue
		}
		desiredIntegration = &desired[i]
		break
	}

	if desiredIntegration == nil {
		return nil
	}

	portalName := p.findPortalName(portalRef)
	if portalID == "" {
		p.planPortalIntegrationUpdate(
			parentNamespace,
			*desiredIntegration,
			portalID,
			portalRef,
			portalName,
			p.buildPortalIntegrationFields(*desiredIntegration),
			nil,
			plan,
		)
		return nil
	}

	p.logger.Debug(
		"Fetching portal integrations",
		"portal_ref", portalRef,
		"portal_id", portalID,
		"integration_ref", desiredIntegration.Ref,
	)
	current, err := p.client.GetPortalIntegrations(ctx, portalID)
	if err != nil {
		identifier := portalRef
		if identifier == "" {
			identifier = portalID
		}
		return fmt.Errorf("failed to get portal integrations for portal %q: %w", identifier, err)
	}

	needsUpdate, updateFields, changedFields := p.shouldUpdatePortalIntegration(current, *desiredIntegration)
	if needsUpdate {
		p.planPortalIntegrationUpdate(
			parentNamespace,
			*desiredIntegration,
			portalID,
			portalRef,
			portalName,
			updateFields,
			changedFields,
			plan,
		)
	}

	return nil
}

func (p *Planner) planPortalIntegrationUpdate(
	parentNamespace string,
	integration resources.PortalIntegrationResource,
	portalID string,
	portalRef string,
	portalName string,
	fields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	if len(fields) == 0 {
		return
	}

	ref := integration.Portal
	if ref == "" {
		ref = portalRef
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalIntegration, integration.Ref),
		ResourceType:  ResourceTypePortalIntegration,
		ResourceRef:   integration.Ref,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     uniqueStrings(p.portalChildDependencies(plan, ref)),
		Namespace:     parentNamespace,
	}

	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: ref,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	p.logger.Debug(
		"Enqueuing portal integrations update",
		"portal_ref", ref,
		"portal_id", portalID,
		"integration_ref", integration.Ref,
		"fields", fields,
	)
	plan.AddChange(change)
}

func (p *Planner) shouldUpdatePortalIntegration(
	current *kkComps.PortalIntegrations,
	desired resources.PortalIntegrationResource,
) (bool, map[string]any, map[string]FieldChange) {
	currentFields := p.buildCurrentPortalIntegrationFields(current)
	desiredFields := p.buildPortalIntegrationFields(desired)
	changedFields := make(map[string]FieldChange)

	for _, field := range []string{FieldGoogleTagManager, FieldGoogleAnalytics4} {
		if !reflect.DeepEqual(currentFields[field], desiredFields[field]) {
			changedFields[field] = FieldChange{
				Old: currentFields[field],
				New: desiredFields[field],
			}
		}
	}

	return len(changedFields) > 0, desiredFields, changedFields
}

func (p *Planner) buildCurrentPortalIntegrationFields(current *kkComps.PortalIntegrations) map[string]any {
	if current == nil {
		return map[string]any{
			FieldGoogleTagManager: nil,
			FieldGoogleAnalytics4: nil,
		}
	}

	return map[string]any{
		FieldGoogleTagManager: p.googleTagManagerIntegrationFields(current.GoogleTagManager),
		FieldGoogleAnalytics4: p.googleAnalytics4IntegrationFields(current.GoogleAnalytics4),
	}
}

func (p *Planner) buildPortalIntegrationFields(integration resources.PortalIntegrationResource) map[string]any {
	return map[string]any{
		FieldGoogleTagManager: p.googleTagManagerIntegrationFields(integration.GoogleTagManager),
		FieldGoogleAnalytics4: p.googleAnalytics4IntegrationFields(integration.GoogleAnalytics4),
	}
}

func (p *Planner) googleTagManagerIntegrationFields(gtm *kkComps.GoogleTagManagerIntegration) map[string]any {
	if gtm == nil {
		return nil
	}

	config := map[string]any{
		FieldID: gtm.ConfigData.ID,
	}
	setOptionalStringField(config, FieldL, gtm.ConfigData.L)
	setOptionalStringField(config, FieldPreview, gtm.ConfigData.Preview)
	setOptionalBoolField(config, FieldCookiesWin, gtm.ConfigData.CookiesWin)
	setOptionalBoolField(config, FieldDebug, gtm.ConfigData.Debug)
	setOptionalBoolField(config, FieldNPA, gtm.ConfigData.Npa)
	setOptionalStringField(config, FieldDataLayer, gtm.ConfigData.DataLayer)
	setOptionalStringField(config, FieldEnvName, gtm.ConfigData.EnvName)
	setOptionalStringField(config, FieldAuthReferrerPolicy, gtm.ConfigData.AuthReferrerPolicy)

	return map[string]any{
		FieldEnabled:    gtm.Enabled,
		FieldType:       string(gtm.Type),
		FieldConfigData: config,
	}
}

func (p *Planner) googleAnalytics4IntegrationFields(ga4 *kkComps.GoogleAnalytics4Integration) map[string]any {
	if ga4 == nil {
		return nil
	}

	config := map[string]any{
		FieldID: ga4.ConfigData.ID,
	}
	setOptionalStringField(config, FieldL, ga4.ConfigData.L)

	return map[string]any{
		FieldEnabled:    ga4.Enabled,
		FieldType:       string(ga4.Type),
		FieldConfigData: config,
	}
}

func setOptionalStringField(fields map[string]any, field string, value *string) {
	if value != nil {
		fields[field] = *value
	}
}

func setOptionalBoolField(fields map[string]any, field string, value *bool) {
	if value != nil {
		fields[field] = *value
	}
}

// Portal Identity Providers planning (collection)

func (p *Planner) planPortalIdentityProvidersChanges(
	ctx context.Context, parentNamespace string, portalID string, portalRef string,
	desired []resources.PortalIdentityProviderResource, plan *Plan,
) error {
	existingProviders := make(map[kkComps.IdentityProviderType]state.PortalIdentityProvider)
	if portalID != "" {
		providers, err := p.listPortalIdentityProviders(ctx, portalID)
		if err != nil {
			if strings.Contains(err.Error(), "portal identity provider API") {
				return nil
			}
			return fmt.Errorf("failed to list existing portal identity providers for portal %s: %w", portalID, err)
		}
		for _, provider := range providers {
			if existing, ok := existingProviders[provider.Type]; ok {
				return fmt.Errorf(
					"multiple existing portal identity providers found with type %q in portal %q (%s and %s)",
					string(provider.Type),
					portalRef,
					existing.ID,
					provider.ID,
				)
			}
			existingProviders[provider.Type] = provider
		}
	}

	desiredTypes := make(map[kkComps.IdentityProviderType]bool)
	for _, provider := range desired {
		if provider.Type == nil {
			continue
		}
		providerType := *provider.Type
		if desiredTypes[providerType] {
			return fmt.Errorf(
				"duplicate portal identity provider type %q found in portal %q: types must be unique within a portal",
				string(providerType),
				portalRef,
			)
		}
		desiredTypes[providerType] = true

		if plan.HasChange(ResourceTypePortalIdentityProvider, provider.GetRef()) {
			continue
		}

		if current, ok := existingProviders[providerType]; ok {
			shouldUpdate, updateFields, changedFields := p.shouldUpdatePortalIdentityProvider(current, provider)
			if shouldUpdate {
				p.planPortalIdentityProviderUpdate(
					parentNamespace,
					current,
					provider,
					portalRef,
					portalID,
					updateFields,
					changedFields,
					plan,
				)
			}
			continue
		}

		if provider.Config != nil && provider.Config.UpdateOIDCIdentityProviderConfig != nil &&
			provider.Config.UpdateOIDCIdentityProviderConfig.BackchannelLogout != nil {
			return fmt.Errorf(
				"portal_identity_provider %q: backchannel_logout is update-only; create without it, then apply with it",
				provider.GetRef(),
			)
		}
		p.planPortalIdentityProviderCreate(parentNamespace, provider, portalID, plan)
	}

	if plan.Metadata.Mode == PlanModeSync {
		for providerType, current := range existingProviders {
			if !desiredTypes[providerType] {
				p.planPortalIdentityProviderDelete(parentNamespace, portalRef, portalID, current, plan)
			}
		}
	}

	return nil
}

func (p *Planner) planPortalIdentityProviderCreate(
	parentNamespace string, provider resources.PortalIdentityProviderResource, portalID string, plan *Plan,
) {
	fields := p.buildAllPortalIdentityProviderFields(provider)
	dependencies := p.portalChildDependencies(plan, provider.Portal)

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalIdentityProvider, provider.GetRef()),
		ResourceType: ResourceTypePortalIdentityProvider,
		ResourceRef:  provider.GetRef(),
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    dependencies,
		Namespace:    parentNamespace,
	}

	if provider.Portal != "" {
		portalName := p.findPortalName(provider.Portal)
		if portalID != "" {
			change.Parent = &ParentInfo{Ref: provider.Portal, ID: portalID}
		} else {
			change.References = map[string]ReferenceInfo{
				FieldPortalID: {Ref: provider.Portal, LookupFields: map[string]string{FieldName: portalName}},
			}
		}
	}

	plan.AddChange(change)
}

func (p *Planner) shouldUpdatePortalIdentityProvider(
	current state.PortalIdentityProvider,
	desired resources.PortalIdentityProviderResource,
) (bool, map[string]any, map[string]FieldChange) {
	updates := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	if desired.Enabled != nil && !p.comparePtrBools(current.Enabled, desired.Enabled) {
		updates[FieldEnabled] = *desired.Enabled
		changedFields[FieldEnabled] = FieldChange{Old: current.Enabled, New: *desired.Enabled}
	}

	if desired.Config != nil && portalIdentityProviderConfigNeedsUpdate(current.Config, desired.Config) {
		payload := portalIdentityProviderConfigDiffValueFromCreate(desired.Config)
		old := portalIdentityProviderConfigDiffValue(current.Config)
		// Omitted PATCH fields remain unchanged; keep that intent out of the preview.
		if newConfig, ok := payload.(map[string]any); ok {
			if _, selected := newConfig[FieldBackchannelLogout]; !selected {
				if oldConfig, ok := old.(map[string]any); ok {
					delete(oldConfig, FieldBackchannelLogout)
				}
			}
		}
		if desiredOIDC := desired.Config.UpdateOIDCIdentityProviderConfig; desiredOIDC != nil &&
			current.Config != nil && current.Config.PortalOIDCIdentityProviderConfig != nil {
			oldConfig := old.(map[string]any)
			oldConfig[FieldClaimMappings] = portalIdentityProviderSelectedClaimMappings(
				current.Config.PortalOIDCIdentityProviderConfig.ClaimMappings, desiredOIDC.ClaimMappings,
			)
		}
		updates[FieldConfig] = payload
		changedFields[FieldConfig] = FieldChange{Old: old, New: payload}
	}

	return len(updates) > 0, updates, changedFields
}

func (p *Planner) planPortalIdentityProviderUpdate(
	parentNamespace string,
	current state.PortalIdentityProvider,
	desired resources.PortalIdentityProviderResource,
	portalRef string,
	portalID string,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalIdentityProvider, desired.GetRef()),
		ResourceType:  ResourceTypePortalIdentityProvider,
		ResourceRef:   desired.GetRef(),
		ResourceID:    current.ID,
		Action:        ActionUpdate,
		Fields:        updateFields,
		ChangedFields: changedFields,
		DependsOn:     p.portalChildDependencies(plan, portalRef),
		Namespace:     parentNamespace,
	}

	if portalRef != "" {
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {Ref: portalRef, LookupFields: map[string]string{FieldName: p.findPortalName(portalRef)}},
		}
		change.Parent = &ParentInfo{Ref: portalRef, ID: portalID}
	}

	plan.AddChange(change)
}

func (p *Planner) planPortalIdentityProviderDelete(
	parentNamespace string, portalRef string, portalID string, provider state.PortalIdentityProvider, plan *Plan,
) {
	fields := map[string]any{FieldType: string(provider.Type)}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalIdentityProvider, provider.ID),
		ResourceType: ResourceTypePortalIdentityProvider,
		ResourceRef:  provider.ID,
		ResourceID:   provider.ID,
		Action:       ActionDelete,
		Fields:       fields,
		Namespace:    parentNamespace,
	}

	if portalRef != "" {
		change.Parent = &ParentInfo{Ref: portalRef, ID: portalID}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {Ref: portalRef, LookupFields: map[string]string{FieldName: p.findPortalName(portalRef)}},
		}
	}

	plan.AddChange(change)
}

func (p *Planner) buildAllPortalIdentityProviderFields(
	provider resources.PortalIdentityProviderResource,
) map[string]any {
	fields := make(map[string]any)
	if provider.Type != nil {
		fields[FieldType] = string(*provider.Type)
	}
	if provider.Enabled != nil {
		fields[FieldEnabled] = *provider.Enabled
	}
	if provider.Config != nil {
		fields[FieldConfig] = portalIdentityProviderConfigDiffValueFromCreate(provider.Config)
	}
	return fields
}

// Project observed claims onto selected PATCH fields so omitted mappings do not appear removed.
func portalIdentityProviderSelectedClaimMappings(
	current *kkComps.OIDCIdentityProviderClaimMappings, desired *kkComps.UpdateOIDCIdentityProviderClaimMappings,
) *kkComps.UpdateOIDCIdentityProviderClaimMappings {
	if desired == nil {
		return nil
	}
	selected := *desired
	if selected.Name != nil {
		selected.Name = current.GetName()
	}
	if selected.Email != nil {
		selected.Email = current.GetEmail()
	}
	if selected.Groups != nil {
		selected.Groups = current.GetGroups()
	}
	return &selected
}

func portalIdentityProviderConfigNeedsUpdate(
	current *kkComps.PortalIdentityProviderConfig,
	desired *kkComps.PortalUpdateIdentityProviderConfig,
) bool {
	if desired == nil {
		return false
	}
	if current == nil || current.Type == "" {
		return true
	}

	switch desired.Type {
	case kkComps.PortalUpdateIdentityProviderConfigTypeUpdateOIDCIdentityProviderConfig:
		if current.Type != kkComps.PortalIdentityProviderConfigTypePortalOIDCIdentityProviderConfig {
			return true
		}
		desiredOIDC := desired.UpdateOIDCIdentityProviderConfig
		currentOIDC := current.PortalOIDCIdentityProviderConfig
		if desiredOIDC == nil || currentOIDC == nil {
			return true
		}
		if currentOIDC.IssuerURL != getString(desiredOIDC.IssuerURL) ||
			currentOIDC.ClientID != getString(desiredOIDC.ClientID) {
			return true
		}
		currentScopes := slices.Clone(currentOIDC.Scopes)
		desiredScopes := slices.Clone(desiredOIDC.Scopes)
		slices.Sort(currentScopes)
		slices.Sort(desiredScopes)
		if !slices.Equal(currentScopes, desiredScopes) {
			return true
		}
		if desiredOIDC.BackchannelLogout != nil && desiredOIDC.BackchannelLogout.Enabled != nil &&
			!reflect.DeepEqual(currentOIDC.GetBackchannelLogout().GetEnabled(), desiredOIDC.BackchannelLogout.Enabled) {
			return true
		}
		for _, values := range [][2]*string{
			{currentOIDC.ClaimMappings.GetName(), desiredOIDC.ClaimMappings.GetName()},
			{currentOIDC.ClaimMappings.GetEmail(), desiredOIDC.ClaimMappings.GetEmail()},
			{currentOIDC.ClaimMappings.GetGroups(), desiredOIDC.ClaimMappings.GetGroups()},
		} {
			if values[1] != nil && !reflect.DeepEqual(values[0], values[1]) {
				return true
			}
		}
		// client_secret is write-only and is never returned by the API, so it is skipped.
		return false
	case kkComps.PortalUpdateIdentityProviderConfigTypeUpdateSAMLIdentityProviderConfig:
		if current.Type != kkComps.PortalIdentityProviderConfigTypePortalSAMLIdentityProviderConfig {
			return true
		}
		desiredSAML := desired.UpdateSAMLIdentityProviderConfig
		currentSAML := current.PortalSAMLIdentityProviderConfig
		if desiredSAML == nil || currentSAML == nil {
			return true
		}
		return !reflect.DeepEqual(desiredSAML.IdpMetadataURL, currentSAML.IdpMetadataURL) ||
			!reflect.DeepEqual(desiredSAML.IdpMetadataXML, currentSAML.IdpMetadataXML)
	default:
		return true
	}
}

func portalIdentityProviderConfigDiffValue(config *kkComps.PortalIdentityProviderConfig) any {
	if config == nil {
		return nil
	}
	if config.PortalOIDCIdentityProviderConfig != nil {
		diffValue := map[string]any{
			FieldType:          "oidc",
			"issuer_url":       config.PortalOIDCIdentityProviderConfig.IssuerURL,
			FieldClientID:      config.PortalOIDCIdentityProviderConfig.ClientID,
			"scopes":           config.PortalOIDCIdentityProviderConfig.Scopes,
			FieldClaimMappings: config.PortalOIDCIdentityProviderConfig.ClaimMappings,
		}
		if logout := config.PortalOIDCIdentityProviderConfig.BackchannelLogout; logout != nil && logout.Enabled != nil {
			diffValue[FieldBackchannelLogout] = map[string]any{FieldEnabled: *logout.Enabled}
		}
		return diffValue
	}
	if config.PortalSAMLIdentityProviderConfig != nil {
		return map[string]any{
			FieldType:          "saml",
			"idp_metadata_url": config.PortalSAMLIdentityProviderConfig.IdpMetadataURL,
			"idp_metadata_xml": config.PortalSAMLIdentityProviderConfig.IdpMetadataXML,
		}
	}
	return nil
}

func portalIdentityProviderConfigDiffValueFromCreate(config *kkComps.PortalUpdateIdentityProviderConfig) any {
	if config == nil {
		return nil
	}
	if config.UpdateOIDCIdentityProviderConfig != nil {
		diffValue := map[string]any{
			FieldType:          "oidc",
			"issuer_url":       getString(config.UpdateOIDCIdentityProviderConfig.IssuerURL),
			FieldClientID:      getString(config.UpdateOIDCIdentityProviderConfig.ClientID),
			"scopes":           config.UpdateOIDCIdentityProviderConfig.Scopes,
			FieldClaimMappings: config.UpdateOIDCIdentityProviderConfig.ClaimMappings,
		}
		if logout := config.UpdateOIDCIdentityProviderConfig.BackchannelLogout; logout != nil && logout.Enabled != nil {
			diffValue[FieldBackchannelLogout] = map[string]any{FieldEnabled: *logout.Enabled}
		}
		if config.UpdateOIDCIdentityProviderConfig.ClientSecret != nil {
			diffValue["client_secret"] = *config.UpdateOIDCIdentityProviderConfig.ClientSecret
		}
		return diffValue
	}
	if config.UpdateSAMLIdentityProviderConfig != nil {
		return map[string]any{
			FieldType:          "saml",
			"idp_metadata_url": config.UpdateSAMLIdentityProviderConfig.IdpMetadataURL,
			"idp_metadata_xml": config.UpdateSAMLIdentityProviderConfig.IdpMetadataXML,
		}
	}
	return nil
}

func (p *Planner) planPortalCustomizationUpdate(
	parentNamespace string, customization resources.PortalCustomizationResource,
	portalName string, portalID string, plan *Plan,
) {
	// Build all fields from the resource
	fields := p.buildAllCustomizationFields(customization)
	p.planPortalCustomizationUpdateWithFields(parentNamespace, customization, portalName, portalID, fields, nil, plan)
}

func (p *Planner) planPortalCustomizationUpdateWithFields(
	parentNamespace string, customization resources.PortalCustomizationResource, portalName string, portalID string,
	fields map[string]any, changedFields map[string]FieldChange, plan *Plan,
) {
	// Only proceed if there are fields to update
	if len(fields) == 0 {
		return
	}

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if customization.Portal != "" {
		// Find the change ID for the parent portal
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == customization.Portal {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	// Portal customization is a singleton resource - always use UPDATE action
	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalCustomization, customization.Ref),
		ResourceType:  ResourceTypePortalCustomization,
		ResourceRef:   customization.Ref,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     dependencies,
		Namespace:     parentNamespace,
	}

	// Store parent portal reference
	if customization.Portal != "" {
		// Set Parent field for proper display and serialization
		change.Parent = &ParentInfo{
			Ref: customization.Portal,
			ID:  portalID, // May be empty if portal doesn't exist yet
		}

		// Also store in References for executor to use
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: customization.Portal,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

// shouldUpdatePortalCustomization compares current and desired customization
func (p *Planner) shouldUpdatePortalCustomization(
	current *kkComps.PortalCustomization,
	desired resources.PortalCustomizationResource,
) (bool, map[string]any, map[string]FieldChange) {
	updates := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	// Compare theme
	if !p.compareTheme(current.Theme, desired.Theme) {
		if desired.Theme != nil {
			newTheme := p.buildThemeFields(desired.Theme)
			updates[FieldTheme] = newTheme
			changedFields[FieldTheme] = FieldChange{
				Old: current.Theme,
				New: newTheme,
			}
		}
	}

	// Compare layout
	if !p.compareStringPtr(current.Layout, desired.Layout) { //nolint:staticcheck // Legacy layout compatibility.
		if desired.Layout != nil { //nolint:staticcheck // Legacy layout compatibility.
			updates[FieldLayout] = *desired.Layout //nolint:staticcheck // Legacy layout compatibility.
			changedFields[FieldLayout] = FieldChange{
				Old: current.Layout,  //nolint:staticcheck // Legacy layout compatibility.
				New: *desired.Layout, //nolint:staticcheck // Legacy layout compatibility.
			}
		}
	}

	// Compare CSS
	if !p.compareStringPtr(current.CSS, desired.CSS) {
		if desired.CSS != nil {
			updates[FieldCSS] = *desired.CSS
			changedFields[FieldCSS] = FieldChange{
				Old: current.CSS,
				New: *desired.CSS,
			}
		}
	}

	// Compare menu
	if !p.compareMenu(current.Menu, desired.Menu) {
		if desired.Menu != nil {
			newMenu := p.buildMenuFields(desired.Menu)
			updates[FieldMenu] = newMenu
			changedFields[FieldMenu] = FieldChange{
				Old: current.Menu,
				New: newMenu,
			}
		}
	}

	if !p.compareSpecRenderer(current.SpecRenderer, desired.SpecRenderer) {
		if desired.SpecRenderer != nil {
			newSpecRenderer := p.buildSpecRendererFields(desired.SpecRenderer)
			updates[FieldSpecRenderer] = newSpecRenderer
			changedFields[FieldSpecRenderer] = FieldChange{
				Old: current.SpecRenderer,
				New: newSpecRenderer,
			}
		}
	}

	if !p.compareStringPtr(current.Robots, desired.Robots) {
		if desired.Robots != nil {
			updates[FieldRobots] = *desired.Robots
			changedFields[FieldRobots] = FieldChange{
				Old: current.Robots,
				New: *desired.Robots,
			}
		}
	}

	return len(updates) > 0, updates, changedFields
}

// buildAllCustomizationFields builds all fields from the customization resource
func (p *Planner) buildAllCustomizationFields(
	customization resources.PortalCustomizationResource,
) map[string]any {
	fields := make(map[string]any)

	// Add theme settings if present
	if customization.Theme != nil {
		fields[FieldTheme] = p.buildThemeFields(customization.Theme)
	}

	// Add layout if present
	if customization.Layout != nil { //nolint:staticcheck // Legacy layout compatibility.
		fields[FieldLayout] = *customization.Layout //nolint:staticcheck // Legacy layout compatibility.
	}

	// Add CSS if present
	if customization.CSS != nil {
		fields[FieldCSS] = *customization.CSS
	}

	// Add menu settings if present
	if customization.Menu != nil {
		fields[FieldMenu] = p.buildMenuFields(customization.Menu)
	}

	if customization.SpecRenderer != nil {
		fields[FieldSpecRenderer] = p.buildSpecRendererFields(customization.SpecRenderer)
	}

	if customization.Robots != nil {
		fields[FieldRobots] = *customization.Robots
	}

	return fields
}

// buildThemeFields constructs theme fields map from theme object
func (p *Planner) buildThemeFields(theme *kkComps.Theme) map[string]any {
	themeFields := make(map[string]any)

	// Add mode if present
	if theme.Mode != nil {
		themeFields["mode"] = string(*theme.Mode)
	}

	// Add name if present
	if theme.Name != nil {
		themeFields[FieldName] = *theme.Name
	}

	if theme.BorderRadius != nil {
		themeFields[FieldBorderRadius] = string(*theme.BorderRadius)
	}

	// Add colors if present
	if theme.Colors != nil {
		colorsFields := make(map[string]any)
		if theme.Colors.Primary != nil {
			colorsFields["primary"] = *theme.Colors.Primary
		}
		themeFields["colors"] = colorsFields
	}

	return themeFields
}

// buildMenuFields constructs menu fields map from menu object
func (p *Planner) buildMenuFields(menu *kkComps.Menu) map[string]any {
	menuFields := make(map[string]any)

	// Add main menu items
	if menu.Main != nil {
		mainMenuItems := make([]map[string]any, 0, len(menu.Main))
		for _, item := range menu.Main {
			mainMenuItems = append(mainMenuItems, buildPortalMenuItemFields(item))
		}
		menuFields[FieldMenuMain] = mainMenuItems
	}

	// Add footer sections
	if menu.FooterSections != nil {
		footerSections := make([]map[string]any, 0, len(menu.FooterSections))
		for _, section := range menu.FooterSections {
			items := make([]map[string]any, 0, len(section.Items))
			for _, item := range section.Items {
				items = append(items, buildPortalMenuItemFields(item))
			}
			sectionMap := map[string]any{
				FieldTitle: section.Title,
				"items":    items,
			}
			footerSections = append(footerSections, sectionMap)
		}
		menuFields[FieldMenuFooterSections] = footerSections
	}

	// Add bottom footer menu items
	if menu.FooterBottom != nil {
		footerBottomItems := make([]map[string]any, 0, len(menu.FooterBottom))
		for _, item := range menu.FooterBottom {
			footerBottomItems = append(footerBottomItems, buildPortalMenuItemFields(item))
		}
		menuFields[FieldMenuFooterBottom] = footerBottomItems
	}

	return menuFields
}

func buildPortalMenuItemFields(item kkComps.PortalMenuItem) map[string]any {
	return map[string]any{
		"path":          item.Path,
		FieldTitle:      item.Title,
		"external":      item.External,
		FieldVisibility: string(item.Visibility),
	}
}

func (p *Planner) buildSpecRendererFields(specRenderer *kkComps.PortalCustomizationSpecRenderer) map[string]any {
	specRendererFields := make(map[string]any)
	if specRenderer.TryItUIAudience != nil {
		specRendererFields[FieldTryItUIAudience] = string(*specRenderer.TryItUIAudience)
	}

	if specRenderer.TryItUI != nil {
		specRendererFields[FieldTryItUI] = *specRenderer.TryItUI
	}
	if specRenderer.TryItInsomnia != nil {
		specRendererFields[FieldTryItInsomnia] = *specRenderer.TryItInsomnia
	}
	if specRenderer.InfiniteScroll != nil {
		specRendererFields[FieldInfiniteScroll] = *specRenderer.InfiniteScroll
	}
	if specRenderer.ShowSchemas != nil {
		specRendererFields[FieldShowSchemas] = *specRenderer.ShowSchemas
	}
	if specRenderer.HideInternal != nil {
		specRendererFields[FieldHideInternal] = *specRenderer.HideInternal
	}
	if specRenderer.HideDeprecated != nil {
		specRendererFields[FieldHideDeprecated] = *specRenderer.HideDeprecated
	}
	if specRenderer.AllowCustomServerUrls != nil {
		specRendererFields[FieldAllowCustomServerURLs] = *specRenderer.AllowCustomServerUrls
	}

	return specRendererFields
}

// compareTheme does deep comparison of theme objects
func (p *Planner) compareTheme(current, desired *kkComps.Theme) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}

	// Compare mode
	if !p.compareModePtr(current.Mode, desired.Mode) {
		return false
	}

	// Compare name
	if !p.compareStringPtr(current.Name, desired.Name) {
		return false
	}

	if !reflect.DeepEqual(current.BorderRadius, desired.BorderRadius) {
		return false
	}

	// Compare colors
	if current.Colors == nil && desired.Colors == nil {
		return true
	}
	if current.Colors == nil || desired.Colors == nil {
		return false
	}

	return p.compareStringPtr(current.Colors.Primary, desired.Colors.Primary)
}

// compareMenu does deep comparison of menu objects
func (p *Planner) compareMenu(current, desired *kkComps.Menu) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}

	if !comparePortalMenuItems(current.Main, desired.Main) {
		return false
	}

	// Compare footer sections
	if len(current.FooterSections) != len(desired.FooterSections) {
		return false
	}
	for i, currentSection := range current.FooterSections {
		desiredSection := desired.FooterSections[i]
		if currentSection.Title != desiredSection.Title ||
			len(currentSection.Items) != len(desiredSection.Items) {
			return false
		}

		// Compare items in section
		if !comparePortalMenuItems(currentSection.Items, desiredSection.Items) {
			return false
		}
	}

	return comparePortalMenuItems(current.FooterBottom, desired.FooterBottom)
}

func comparePortalMenuItems(current, desired []kkComps.PortalMenuItem) bool {
	if len(current) != len(desired) {
		return false
	}

	for i, currentItem := range current {
		desiredItem := desired[i]
		if currentItem.Path != desiredItem.Path ||
			currentItem.Title != desiredItem.Title ||
			currentItem.External != desiredItem.External ||
			currentItem.Visibility != desiredItem.Visibility {
			return false
		}
	}

	return true
}

func (p *Planner) compareSpecRenderer(current, desired *kkComps.PortalCustomizationSpecRenderer) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}

	return reflect.DeepEqual(current.TryItUIAudience, desired.TryItUIAudience) &&
		p.compareBoolPtr(current.TryItUI, desired.TryItUI) &&
		p.compareBoolPtr(current.TryItInsomnia, desired.TryItInsomnia) &&
		p.compareBoolPtr(current.InfiniteScroll, desired.InfiniteScroll) &&
		p.compareBoolPtr(current.ShowSchemas, desired.ShowSchemas) &&
		p.compareBoolPtr(current.HideInternal, desired.HideInternal) &&
		p.compareBoolPtr(current.HideDeprecated, desired.HideDeprecated) &&
		p.compareBoolPtr(current.AllowCustomServerUrls, desired.AllowCustomServerUrls)
}

// compareStringPtr compares two string pointers
func (p *Planner) compareStringPtr(current, desired *string) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}
	return *current == *desired
}

func (p *Planner) compareBoolPtr(current, desired *bool) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}
	return *current == *desired
}

// compareModePtr compares two PortalCustomizationMode pointers
func (p *Planner) compareModePtr(current, desired *kkComps.PortalCustomizationMode) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}
	return *current == *desired
}

func (p *Planner) comparePtrBools(current, desired *bool) bool {
	if current == nil && desired == nil {
		return true
	}
	if current == nil || desired == nil {
		return false
	}
	return *current == *desired
}

func (p *Planner) compareBoolToPtr(current bool, desired *bool) bool {
	if desired == nil {
		return true
	}
	return current == *desired
}

// Portal Custom Domain planning

func (p *Planner) planPortalCustomDomainsChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalCustomDomainResource,
	plan *Plan,
) error {
	portalName := p.findPortalName(portalRef)
	return reconcileOptionalPortalSingleton(ResourceTypePortalCustomDomain, portalID, portalRef, desired,
		optionalPortalSingletonOperations[resources.PortalCustomDomainResource, state.PortalCustomDomain]{
			desiredRef: func(desired resources.PortalCustomDomainResource) string { return desired.GetRef() },
			fetch: func() (*state.PortalCustomDomain, error) {
				return p.client.GetPortalCustomDomain(ctx, portalID)
			},
			create: func(desired resources.PortalCustomDomainResource) string {
				return p.planPortalCustomDomainCreate(
					parentNamespace, desired, portalID, portalRef, portalName, plan,
				)
			},
			reconcile: func(current *state.PortalCustomDomain, desired resources.PortalCustomDomainResource) {
				if p.portalCustomDomainNeedsReplacement(current, desired) {
					deleteID := p.planPortalCustomDomainDelete(
						parentNamespace, portalRef, portalID, portalName, current, desired.Ref, plan,
					)
					p.planPortalCustomDomainCreate(
						parentNamespace, desired, portalID, portalRef, portalName, plan, deleteID,
					)
					return
				}
				if current.Enabled != desired.Enabled {
					p.planPortalCustomDomainUpdate(
						parentNamespace, current, desired, portalID, portalRef, portalName, plan,
					)
				}
			},
			remove: func(current *state.PortalCustomDomain) {
				p.planPortalCustomDomainDelete(parentNamespace, portalRef, portalID, portalName, current, "", plan)
			},
			clientType:         "portal custom domain API",
			description:        "portal custom domain",
			unavailableWarning: "unable to inspect existing portal custom domain – assuming create is required",
		}, plan)
}

func (p *Planner) planPortalCustomDomainCreate(
	parentNamespace string,
	domain resources.PortalCustomDomainResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
	extraDeps ...string,
) string {
	fields := map[string]any{
		FieldHostname: domain.Hostname,
		FieldEnabled:  domain.Enabled,
	}

	switch {
	case domain.Ssl.CustomCertificate != nil:
		sslFields := map[string]any{
			"domain_verification_method": domain.Ssl.CustomCertificate.GetDomainVerificationMethod(),
			"custom_certificate":         domain.Ssl.CustomCertificate.GetCustomCertificate(),
			"custom_private_key":         domain.Ssl.CustomCertificate.GetCustomPrivateKey(),
		}
		if skip := domain.Ssl.CustomCertificate.GetSkipCaCheck(); skip != nil {
			sslFields["skip_ca_check"] = *skip
		}
		fields[FieldSSL] = sslFields
	case domain.Ssl.HTTP != nil:
		fields[FieldSSL] = map[string]any{
			"domain_verification_method": domain.Ssl.HTTP.GetDomainVerificationMethod(),
		}
	}

	deps := append(p.portalChildDependencies(plan, domain.Portal), extraDeps...)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalCustomDomain, domain.Ref),
		ResourceType: ResourceTypePortalCustomDomain,
		ResourceRef:  domain.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    uniqueStrings(deps),
		Namespace:    parentNamespace,
		ResourceMonikers: map[string]string{
			FieldHostname: domain.Hostname,
		},
	}

	ref := domain.Portal
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}

		refInfo := ReferenceInfo{
			Ref: ref,
			ID:  portalID,
		}
		if portalName != "" {
			refInfo.LookupFields = map[string]string{
				FieldName: portalName,
			}
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: refInfo,
		}
	}

	plan.AddChange(change)
	return change.ID
}

func (p *Planner) planPortalCustomDomainUpdate(
	parentNamespace string,
	currentDomain *state.PortalCustomDomain,
	domain resources.PortalCustomDomainResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) string {
	deps := p.portalChildDependencies(plan, domain.Portal)
	fields := map[string]any{
		FieldEnabled: domain.Enabled,
	}
	var changedFields map[string]FieldChange
	if currentDomain != nil {
		changedFields = map[string]FieldChange{
			FieldEnabled: {
				Old: currentDomain.Enabled,
				New: domain.Enabled,
			},
		}
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionUpdate, ResourceTypePortalCustomDomain, domain.Ref),
		ResourceType: ResourceTypePortalCustomDomain,
		ResourceRef:  domain.Ref,
		ResourceID:   portalID,
		Action:       ActionUpdate,
		Fields:       fields,
		DependsOn:    uniqueStrings(deps),
		Namespace:    parentNamespace,
		ResourceMonikers: map[string]string{
			FieldHostname: domain.Hostname,
		},
	}
	if len(changedFields) > 0 {
		change.ChangedFields = changedFields
	}

	ref := domain.Portal
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}
		refInfo := ReferenceInfo{
			Ref: ref,
			ID:  portalID,
		}
		if portalName != "" {
			refInfo.LookupFields = map[string]string{
				FieldName: portalName,
			}
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: refInfo,
		}
	}

	plan.AddChange(change)
	return change.ID
}

func (p *Planner) planPortalCustomDomainDelete(
	parentNamespace string,
	portalRef string,
	portalID string,
	portalName string,
	current *state.PortalCustomDomain,
	domainRef string,
	plan *Plan,
) string {
	ref := domainRef
	if ref == "" {
		if portalRef != "" {
			ref = fmt.Sprintf("%s__custom_domain", portalRef)
		} else {
			ref = fmt.Sprintf("%s__custom_domain", portalID)
		}
	}

	deps := p.portalChildDependencies(plan, portalRef)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalCustomDomain, ref),
		ResourceType: ResourceTypePortalCustomDomain,
		ResourceRef:  ref,
		ResourceID:   portalID,
		Action:       ActionDelete,
		DependsOn:    uniqueStrings(deps),
		Namespace:    parentNamespace,
	}

	if current != nil {
		change.Fields = map[string]any{
			FieldHostname:                current.Hostname,
			"domain_verification_method": current.DomainVerificationMethod,
			FieldEnabled:                 current.Enabled,
		}
		change.ResourceMonikers = map[string]string{
			FieldHostname: current.Hostname,
		}
	}

	if portalRef != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: portalRef,
			ID:  portalID,
		}

		refInfo := ReferenceInfo{
			Ref: portalRef,
			ID:  portalID,
		}
		if portalName != "" {
			refInfo.LookupFields = map[string]string{
				FieldName: portalName,
			}
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: refInfo,
		}
	}

	plan.AddChange(change)
	return change.ID
}

func (p *Planner) portalAssetNeedsUpdate(
	ctx context.Context,
	portalID string,
	desiredDataURL string,
	fetchCurrent func(context.Context, string) (string, error),
) (bool, string, error) {
	if portalID == "" {
		return true, "", nil
	}

	currentDataURL, err := fetchCurrent(ctx, portalID)
	if err != nil {
		var sdkErr *kkErrors.SDKError
		if errors.As(err, &sdkErr) && sdkErr.StatusCode == http.StatusNotFound {
			return true, "", nil
		}
		return false, "", err
	}

	if currentDataURL == "" {
		return true, currentDataURL, nil
	}

	equal, err := dataURLsEqual(desiredDataURL, currentDataURL)
	if err != nil {
		return false, "", err
	}

	return !equal, currentDataURL, nil
}

func dataURLsEqual(desired string, current string) (bool, error) {
	desiredBytes, err := decodeDataURL(desired)
	if err != nil {
		return false, fmt.Errorf("decode desired data URL: %w", err)
	}

	currentBytes, err := decodeDataURL(current)
	if err != nil {
		return false, fmt.Errorf("decode current data URL: %w", err)
	}

	return bytes.Equal(desiredBytes, currentBytes), nil
}

func decodeDataURL(dataURL string) ([]byte, error) {
	if !strings.HasPrefix(dataURL, "data:") {
		return nil, fmt.Errorf("invalid data URL: missing data prefix")
	}

	parts := strings.SplitN(dataURL, ",", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid data URL: missing comma separator")
	}

	meta := parts[0]
	payload := parts[1]

	if strings.Contains(meta, ";base64") {
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, fmt.Errorf("decode base64 payload: %w", err)
		}
		return decoded, nil
	}

	decoded, err := url.PathUnescape(payload)
	if err != nil {
		return nil, fmt.Errorf("decode url-escaped payload: %w", err)
	}

	return []byte(decoded), nil
}

// Portal Asset Logo planning (singleton)

func (p *Planner) planPortalAssetLogosChanges(
	ctx context.Context, plannerCtx *Config, parentNamespace string,
	desired []resources.PortalAssetLogoResource, plan *Plan,
) error {
	namespace := plannerCtx.Namespace
	existingPortals, _ := p.listManagedPortals(ctx, []string{namespace})
	portalNameToID := make(map[string]string)
	for _, portal := range existingPortals {
		portalNameToID[portal.Name] = portal.ID
	}

	for _, desiredLogo := range desired {
		if plan.HasChange(ResourceTypePortalAssetLogo, desiredLogo.GetRef()) {
			continue
		}

		if p.isPortalExternal(desiredLogo.Portal) {
			continue
		}

		var portalName, portalID string
		for _, portal := range p.desiredPortals {
			if portal.Ref == desiredLogo.Portal {
				portalName = portal.Name
				portalID = portalNameToID[portalName]
				break
			}
		}

		// If portal doesn't exist, plan with empty ID for runtime resolution
		needsUpdate, currentDataURL, err := p.portalAssetNeedsUpdate(
			ctx,
			portalID,
			*desiredLogo.File,
			p.client.GetPortalAssetLogo,
		)
		if err != nil {
			return fmt.Errorf("failed to compare portal asset logo for portal %q: %w", desiredLogo.Portal, err)
		}
		if !needsUpdate {
			p.logger.Debug(
				"Skipping portal asset logo update; no changes detected",
				slog.String("portal", desiredLogo.Portal),
			)
			continue
		}

		p.planPortalAssetLogoUpdate(
			parentNamespace,
			desiredLogo.Portal,
			portalName,
			portalID,
			*desiredLogo.File,
			currentDataURL,
			plan,
		)
	}

	return nil
}

func (p *Planner) planPortalAssetLogoUpdate(
	parentNamespace, portalRef, portalName, portalID, dataURL, currentDataURL string, plan *Plan,
) {
	ref := fmt.Sprintf("%s-logo", portalRef)

	fields := map[string]any{
		FieldDataURL: dataURL,
	}
	var changedFields map[string]FieldChange
	if portalID != "" {
		changedFields = map[string]FieldChange{
			FieldDataURL: {
				Old: currentDataURL,
				New: dataURL,
			},
		}
	}

	// Find portal creation dependency if portal doesn't exist yet
	deps := []string{}
	if portalID == "" {
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == portalRef {
				deps = append(deps, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalAssetLogo, ref),
		ResourceType:  ResourceTypePortalAssetLogo,
		ResourceRef:   ref,
		Action:        ActionUpdate, // Always UPDATE for singletons
		Fields:        fields,
		ChangedFields: changedFields,
		Namespace:     parentNamespace,
		DependsOn:     uniqueStrings(deps),
	}

	// Set parent info for runtime resolution (follows pattern from customization/auth_settings)
	change.Parent = &ParentInfo{
		Ref: portalRef,
		ID:  portalID, // May be empty if portal doesn't exist yet
	}

	// Also store in References for executor to use
	change.References = map[string]ReferenceInfo{
		FieldPortalID: {
			Ref: portalRef,
			LookupFields: map[string]string{
				FieldName: portalName,
			},
		},
	}

	plan.AddChange(change)
}

// Portal Asset Favicon planning (singleton)

func (p *Planner) planPortalAssetFaviconsChanges(
	ctx context.Context, plannerCtx *Config, parentNamespace string,
	desired []resources.PortalAssetFaviconResource, plan *Plan,
) error {
	namespace := plannerCtx.Namespace
	existingPortals, _ := p.listManagedPortals(ctx, []string{namespace})
	portalNameToID := make(map[string]string)
	for _, portal := range existingPortals {
		portalNameToID[portal.Name] = portal.ID
	}

	for _, desiredFavicon := range desired {
		if plan.HasChange(ResourceTypePortalAssetFavicon, desiredFavicon.GetRef()) {
			continue
		}

		if p.isPortalExternal(desiredFavicon.Portal) {
			continue
		}

		var portalName, portalID string
		for _, portal := range p.desiredPortals {
			if portal.Ref == desiredFavicon.Portal {
				portalName = portal.Name
				portalID = portalNameToID[portalName]
				break
			}
		}

		// If portal doesn't exist, plan with empty ID for runtime resolution
		needsUpdate, currentDataURL, err := p.portalAssetNeedsUpdate(
			ctx,
			portalID,
			*desiredFavicon.File,
			p.client.GetPortalAssetFavicon,
		)
		if err != nil {
			return fmt.Errorf("failed to compare portal asset favicon for portal %q: %w", desiredFavicon.Portal, err)
		}
		if !needsUpdate {
			p.logger.Debug(
				"Skipping portal asset favicon update; no changes detected",
				slog.String("portal", desiredFavicon.Portal),
			)
			continue
		}

		p.planPortalAssetFaviconUpdate(
			parentNamespace,
			desiredFavicon.Portal,
			portalName,
			portalID,
			*desiredFavicon.File,
			currentDataURL,
			plan,
		)
	}

	return nil
}

func (p *Planner) planPortalAssetFaviconUpdate(
	parentNamespace, portalRef, portalName, portalID, dataURL, currentDataURL string, plan *Plan,
) {
	ref := fmt.Sprintf("%s-favicon", portalRef)

	fields := map[string]any{
		FieldDataURL: dataURL,
	}
	var changedFields map[string]FieldChange
	if portalID != "" {
		changedFields = map[string]FieldChange{
			FieldDataURL: {
				Old: currentDataURL,
				New: dataURL,
			},
		}
	}

	// Find portal creation dependency if portal doesn't exist yet
	deps := []string{}
	if portalID == "" {
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == portalRef {
				deps = append(deps, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalAssetFavicon, ref),
		ResourceType:  ResourceTypePortalAssetFavicon,
		ResourceRef:   ref,
		Action:        ActionUpdate, // Always UPDATE for singletons
		Fields:        fields,
		ChangedFields: changedFields,
		Namespace:     parentNamespace,
		DependsOn:     uniqueStrings(deps),
	}

	// Set parent info for runtime resolution (follows pattern from customization/auth_settings)
	change.Parent = &ParentInfo{
		Ref: portalRef,
		ID:  portalID, // May be empty if portal doesn't exist yet
	}

	// Also store in References for executor to use
	change.References = map[string]ReferenceInfo{
		FieldPortalID: {
			Ref: portalRef,
			LookupFields: map[string]string{
				FieldName: portalName,
			},
		},
	}

	plan.AddChange(change)
}

func (p *Planner) portalChildDependencies(plan *Plan, portalRef string) []string {
	if portalRef == "" {
		return nil
	}

	for _, change := range plan.Changes {
		if change.ResourceType == ResourceTypePortal && change.ResourceRef == portalRef {
			return []string{change.ID}
		}
	}

	return nil
}

func (p *Planner) findPortalName(portalRef string) string {
	if portalRef == "" {
		return ""
	}
	for _, portal := range p.desiredPortals {
		if portal.Ref == portalRef {
			return portal.Name
		}
	}
	return ""
}

func (p *Planner) isPortalExternal(portalRef string) bool {
	if portalRef == "" {
		return false
	}
	for _, portal := range p.desiredPortals {
		if portal.Ref == portalRef {
			return portal.IsExternal()
		}
	}
	return false
}

func (p *Planner) portalCustomDomainNeedsReplacement(
	current *state.PortalCustomDomain,
	desired resources.PortalCustomDomainResource,
) bool {
	if current == nil {
		return true
	}

	if desired.Hostname != "" && !strings.EqualFold(current.Hostname, desired.Hostname) {
		return true
	}

	desiredMethod, desiredSkip := p.desiredPortalCustomDomainSSLConfig(desired)
	currentMethod := strings.ToLower(current.DomainVerificationMethod)

	if desiredMethod != "" && !strings.EqualFold(currentMethod, desiredMethod) {
		return true
	}

	if desiredSkip != boolValue(current.SkipCACheck) {
		return true
	}

	return false
}

// Portal Email Config planning

func (p *Planner) planPortalEmailConfigsChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalEmailConfigResource,
	plan *Plan,
) error {
	portalName := p.findPortalName(portalRef)
	return reconcileOptionalPortalSingleton(ResourceTypePortalEmailConfig, portalID, portalRef, desired,
		optionalPortalSingletonOperations[resources.PortalEmailConfigResource, kkComps.PortalEmailConfig]{
			desiredRef: func(desired resources.PortalEmailConfigResource) string { return desired.GetRef() },
			fetch: func() (*kkComps.PortalEmailConfig, error) {
				return p.client.GetPortalEmailConfig(ctx, portalID)
			},
			create: func(desired resources.PortalEmailConfigResource) string {
				return p.planPortalEmailConfigCreate(
					parentNamespace, desired, portalID, portalRef, portalName, plan,
				)
			},
			reconcile: func(current *kkComps.PortalEmailConfig, desired resources.PortalEmailConfigResource) {
				needsUpdate, fields, changed := p.shouldUpdatePortalEmailConfig(current, desired)
				if needsUpdate {
					p.planPortalEmailConfigUpdate(
						parentNamespace, desired, portalID, portalRef, portalName, current.ID, fields, changed, plan,
					)
				}
			},
			remove: func(_ *kkComps.PortalEmailConfig) {
				p.planPortalEmailConfigDelete(parentNamespace, portalRef, portalID, portalName, plan)
			},
			clientType:         "portal emails API",
			description:        "portal email config",
			unavailableWarning: "unable to inspect existing portal email config – assuming create is required",
		}, plan)
}

// Portal Audit Log Webhook planning

func (p *Planner) planPortalAuditLogWebhooksChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalAuditLogWebhookResource,
	plan *Plan,
) error {
	portalName := p.findPortalName(portalRef)
	return reconcileOptionalPortalSingleton(ResourceTypePortalAuditLogWebhook, portalID, portalRef, desired,
		optionalPortalSingletonOperations[resources.PortalAuditLogWebhookResource, kkComps.PortalAuditLogWebhook]{
			desiredRef: func(desired resources.PortalAuditLogWebhookResource) string { return desired.GetRef() },
			fetch: func() (*kkComps.PortalAuditLogWebhook, error) {
				current, err := p.client.GetPortalAuditLogWebhook(ctx, portalID)
				if err != nil {
					return nil, err
				}
				if !portalAuditLogWebhookConfigured(current) {
					return nil, nil
				}
				return current, nil
			},
			create: func(desired resources.PortalAuditLogWebhookResource) string {
				return p.planPortalAuditLogWebhookCreate(
					parentNamespace, desired, portalID, portalRef, portalName, plan,
				)
			},
			reconcile: func(current *kkComps.PortalAuditLogWebhook, desired resources.PortalAuditLogWebhookResource) {
				needsUpdate, fields, changed := p.shouldUpdatePortalAuditLogWebhook(current, desired)
				if needsUpdate {
					p.planPortalAuditLogWebhookUpdate(
						parentNamespace, desired, portalID, portalRef, portalName, fields, changed, plan,
					)
				}
			},
			remove: func(_ *kkComps.PortalAuditLogWebhook) {
				p.planPortalAuditLogWebhookDelete(parentNamespace, portalRef, portalID, portalName, plan)
			},
			clientType:         "portal audit logs API",
			description:        "portal audit-log webhook",
			unavailableWarning: "unable to inspect existing portal audit-log webhook - assuming create is required",
		}, plan)
}

func (p *Planner) planPortalAuditLogWebhookCreate(
	parentNamespace string,
	webhook resources.PortalAuditLogWebhookResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) string {
	fields, destinationRef := p.buildPortalAuditLogWebhookFields(webhook)

	deps := p.portalChildDependencies(plan, webhook.Portal)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalAuditLogWebhook, webhook.Ref),
		ResourceType: ResourceTypePortalAuditLogWebhook,
		ResourceRef:  webhook.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    uniqueStrings(deps),
		Namespace:    parentNamespace,
	}

	p.setPortalAuditLogWebhookReferences(&change, webhook.Portal, portalID, portalRef, portalName, destinationRef)
	plan.AddChange(change)
	return change.ID
}

func (p *Planner) planPortalAuditLogWebhookUpdate(
	parentNamespace string,
	webhook resources.PortalAuditLogWebhookResource,
	portalID string,
	portalRef string,
	portalName string,
	fields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	_, destinationRef := p.buildPortalAuditLogWebhookFields(webhook)

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalAuditLogWebhook, webhook.Ref),
		ResourceType:  ResourceTypePortalAuditLogWebhook,
		ResourceRef:   webhook.Ref,
		ResourceID:    portalID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     p.portalChildDependencies(plan, webhook.Portal),
		Namespace:     parentNamespace,
	}

	p.setPortalAuditLogWebhookReferences(&change, webhook.Portal, portalID, portalRef, portalName, destinationRef)
	plan.AddChange(change)
}

func (p *Planner) planPortalAuditLogWebhookDelete(
	parentNamespace string,
	portalRef string,
	portalID string,
	portalName string,
	plan *Plan,
) {
	ref := portalRef
	if ref == "" {
		ref = fmt.Sprintf("%s__audit_log_webhook", portalID)
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalAuditLogWebhook, ref),
		ResourceType: ResourceTypePortalAuditLogWebhook,
		ResourceRef:  ref,
		ResourceID:   portalID,
		Action:       ActionDelete,
		DependsOn:    p.portalChildDependencies(plan, portalRef),
		Namespace:    parentNamespace,
	}

	p.setPortalAuditLogWebhookReferences(&change, portalRef, portalID, portalRef, portalName, nil)
	plan.AddChange(change)
}

func (p *Planner) shouldUpdatePortalAuditLogWebhook(
	current *kkComps.PortalAuditLogWebhook,
	desired resources.PortalAuditLogWebhookResource,
) (bool, map[string]any, map[string]FieldChange) {
	updateFields, _ := p.buildPortalAuditLogWebhookFields(desired)
	changedFields := make(map[string]FieldChange)

	if current == nil {
		for field, newValue := range updateFields {
			changedFields[field] = FieldChange{Old: nil, New: newValue}
		}
		return len(updateFields) > 0, updateFields, changedFields
	}

	if desired.Enabled != nil {
		currentEnabled := boolValue(current.Enabled)
		if currentEnabled != *desired.Enabled {
			changedFields[FieldEnabled] = FieldChange{Old: currentEnabled, New: *desired.Enabled}
		} else {
			delete(updateFields, FieldEnabled)
		}
	}

	if desired.AuditLogDestinationID != "" {
		desiredDestinationID, _ := p.resolveAuditLogDestinationReference(desired.AuditLogDestinationID)
		currentDestinationID := getString(current.AuditLogDestinationID)
		if currentDestinationID != desiredDestinationID {
			changedFields[FieldAuditLogDestinationID] = FieldChange{
				Old: currentDestinationID,
				New: desiredDestinationID,
			}
		} else {
			delete(updateFields, FieldAuditLogDestinationID)
		}
	}

	return len(updateFields) > 0, updateFields, changedFields
}

func (p *Planner) buildPortalAuditLogWebhookFields(
	webhook resources.PortalAuditLogWebhookResource,
) (map[string]any, *ReferenceInfo) {
	fields := map[string]any{}

	if webhook.Enabled != nil {
		fields[FieldEnabled] = *webhook.Enabled
	}

	destinationID, destinationRef := p.resolveAuditLogDestinationReference(webhook.AuditLogDestinationID)
	if destinationID != "" {
		fields[FieldAuditLogDestinationID] = destinationID
	}

	return fields, destinationRef
}

func (p *Planner) resolveAuditLogDestinationReference(value string) (string, *ReferenceInfo) {
	if value == "" {
		return "", nil
	}

	ref := ""
	if tags.IsRefPlaceholder(value) {
		parsedRef, _, ok := tags.ParseRefPlaceholder(value)
		if ok {
			ref = parsedRef
		}
	} else if p.resources != nil {
		if resource, ok := p.resources.GetResourceByRef(value); ok &&
			resource.GetType() == resources.ResourceTypeAuditLogWebhookDestination {
			ref = value
		}
	}

	if ref == "" {
		return value, nil
	}

	refInfo := &ReferenceInfo{Ref: ref}
	if p.resources != nil {
		if resource, ok := p.resources.GetResourceByRef(ref); ok {
			refInfo.ID = resource.GetKonnectID()
			refInfo.LookupFields = map[string]string{
				FieldName: resource.GetMoniker(),
			}
		}
	}
	if refInfo.ID == "" {
		refInfo.ID = resources.UnknownReferenceID
	}
	return refInfo.ID, refInfo
}

func (p *Planner) setPortalAuditLogWebhookReferences(
	change *PlannedChange,
	webhookPortalRef string,
	portalID string,
	portalRef string,
	portalName string,
	destinationRef *ReferenceInfo,
) {
	ref := webhookPortalRef
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: ref,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	if destinationRef != nil {
		if change.References == nil {
			change.References = make(map[string]ReferenceInfo)
		}
		change.References[FieldAuditLogDestinationID] = *destinationRef
	}
}

func portalAuditLogWebhookConfigured(current *kkComps.PortalAuditLogWebhook) bool {
	if current == nil {
		return false
	}
	if current.Enabled != nil && *current.Enabled {
		return true
	}
	return getString(current.AuditLogDestinationID) != ""
}

func (p *Planner) planPortalEmailConfigCreate(
	parentNamespace string,
	cfg resources.PortalEmailConfigResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) string {
	fields := p.buildPortalEmailConfigFields(cfg)

	deps := p.portalChildDependencies(plan, cfg.Portal)
	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalEmailConfig, cfg.Ref),
		ResourceType: ResourceTypePortalEmailConfig,
		ResourceRef:  cfg.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    uniqueStrings(deps),
		Namespace:    parentNamespace,
	}

	ref := cfg.Portal
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: ref,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
	return change.ID
}

func (p *Planner) planPortalEmailConfigUpdate(
	parentNamespace string,
	cfg resources.PortalEmailConfigResource,
	portalID string,
	portalRef string,
	portalName string,
	resourceID string,
	fields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalEmailConfig, cfg.Ref),
		ResourceType:  ResourceTypePortalEmailConfig,
		ResourceRef:   cfg.Ref,
		ResourceID:    resourceID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     p.portalChildDependencies(plan, cfg.Portal),
		Namespace:     parentNamespace,
	}

	ref := cfg.Portal
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: ref,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

func (p *Planner) planPortalEmailConfigDelete(
	parentNamespace string,
	portalRef string,
	portalID string,
	portalName string,
	plan *Plan,
) {
	ref := portalRef
	if ref == "" {
		ref = fmt.Sprintf("%s__email_config", portalID)
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalEmailConfig, ref),
		ResourceType: ResourceTypePortalEmailConfig,
		ResourceRef:  ref,
		ResourceID:   portalID,
		Action:       ActionDelete,
		DependsOn:    p.portalChildDependencies(plan, portalRef),
		Namespace:    parentNamespace,
	}

	if portalRef != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: portalRef,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: portalRef,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

func (p *Planner) shouldUpdatePortalEmailConfig(
	current *kkComps.PortalEmailConfig,
	desired resources.PortalEmailConfigResource,
) (bool, map[string]any, map[string]FieldChange) {
	updateFields := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	if current == nil {
		fields := p.buildPortalEmailConfigFields(desired)
		for field, newValue := range fields {
			changedFields[field] = FieldChange{
				Old: nil,
				New: newValue,
			}
		}
		return len(fields) > 0, fields, changedFields
	}

	if desired.DomainNameSet {
		currentDomain := getString(current.DomainName)
		if desired.DomainName == nil {
			if currentDomain != "" {
				updateFields[FieldDomainName] = nil
				changedFields[FieldDomainName] = FieldChange{
					Old: currentDomain,
					New: nil,
				}
			}
		} else if currentDomain != *desired.DomainName {
			updateFields[FieldDomainName] = *desired.DomainName
			changedFields[FieldDomainName] = FieldChange{
				Old: currentDomain,
				New: *desired.DomainName,
			}
		}
	}

	if desired.FromNameSet {
		currentFromName := getString(current.FromName)
		if desired.FromName == nil {
			if currentFromName != "" {
				updateFields[FieldFromName] = nil
				changedFields[FieldFromName] = FieldChange{
					Old: currentFromName,
					New: nil,
				}
			}
		} else if *desired.FromName != currentFromName {
			updateFields[FieldFromName] = *desired.FromName
			changedFields[FieldFromName] = FieldChange{
				Old: currentFromName,
				New: *desired.FromName,
			}
		}
	}

	if desired.FromEmailSet {
		currentFromEmail := getString(current.FromEmail)
		if desired.FromEmail == nil {
			if currentFromEmail != "" {
				updateFields[FieldFromEmail] = nil
				changedFields[FieldFromEmail] = FieldChange{
					Old: currentFromEmail,
					New: nil,
				}
			}
		} else if *desired.FromEmail != currentFromEmail {
			updateFields[FieldFromEmail] = *desired.FromEmail
			changedFields[FieldFromEmail] = FieldChange{
				Old: currentFromEmail,
				New: *desired.FromEmail,
			}
		}
	}

	if desired.ReplyToEmailSet {
		currentReplyToEmail := getString(current.ReplyToEmail)
		if desired.ReplyToEmail == nil {
			if currentReplyToEmail != "" {
				updateFields[FieldReplyToEmail] = nil
				changedFields[FieldReplyToEmail] = FieldChange{
					Old: currentReplyToEmail,
					New: nil,
				}
			}
		} else if *desired.ReplyToEmail != currentReplyToEmail {
			updateFields[FieldReplyToEmail] = *desired.ReplyToEmail
			changedFields[FieldReplyToEmail] = FieldChange{
				Old: currentReplyToEmail,
				New: *desired.ReplyToEmail,
			}
		}
	}

	return len(updateFields) > 0, updateFields, changedFields
}

// Portal Email Templates planning

func (p *Planner) planPortalEmailTemplatesChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	portalName string,
	desired []resources.PortalEmailTemplateResource,
	plan *Plan,
) error {
	if len(desired) == 0 && plan.Metadata.Mode != PlanModeSync {
		return nil
	}

	existing := make(map[string]state.PortalEmailTemplate)
	if portalID != "" {
		templates, err := p.client.ListPortalCustomEmailTemplates(ctx, portalID)
		if err != nil {
			if state.IsAPIClientError(err) && len(desired) == 0 {
				return nil
			}
			if !strings.Contains(err.Error(), "not found") {
				return fmt.Errorf("failed to list portal email templates: %w", err)
			}
		} else {
			for _, tpl := range templates {
				existing[tpl.Name] = tpl
			}
		}
	}

	return reconcileIndexedChildren(desired, existing,
		indexedChildOperations[resources.PortalEmailTemplateResource, state.PortalEmailTemplate]{
			key: func(tpl resources.PortalEmailTemplateResource) (string, bool) {
				// Already-planned templates still retain their names during sync.
				return string(tpl.Name), true
			},
			create: func(tpl resources.PortalEmailTemplateResource) error {
				if !plan.HasChange(ResourceTypePortalEmailTemplate, tpl.GetRef()) {
					p.planPortalEmailTemplateCreate(parentNamespace, tpl, portalID, portalRef, portalName, plan)
				}
				return nil
			},
			matched: func(tpl resources.PortalEmailTemplateResource, current state.PortalEmailTemplate) error {
				if plan.HasChange(ResourceTypePortalEmailTemplate, tpl.GetRef()) {
					return nil
				}
				var currentDetails *state.PortalEmailTemplate
				if portalID != "" {
					full, err := p.client.GetPortalCustomEmailTemplate(
						ctx,
						portalID,
						kkComps.EmailTemplateName(current.Name),
					)
					if err != nil {
						return fmt.Errorf(
							"failed to fetch portal email template %s for comparison: %w",
							current.Name,
							err,
						)
					}
					currentDetails = full
				}
				if currentDetails == nil {
					currentDetails = &current
				}

				needsUpdate, fields, changedFields := p.shouldUpdatePortalEmailTemplate(currentDetails, tpl)
				if needsUpdate {
					p.planPortalEmailTemplateUpdate(
						parentNamespace,
						tpl,
						portalID,
						portalRef,
						portalName,
						fields,
						changedFields,
						plan,
					)
				}
				return nil
			},
			remove: func(_ string, tpl state.PortalEmailTemplate) {
				p.planPortalEmailTemplateDelete(parentNamespace, portalRef, portalID, portalName, tpl, plan)
			},
		}, plan.Metadata.Mode == PlanModeSync && portalID != "")
}

func (p *Planner) planPortalEmailTemplateCreate(
	parentNamespace string,
	tpl resources.PortalEmailTemplateResource,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) {
	fields := p.buildPortalEmailTemplateFields(tpl)

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalEmailTemplate, tpl.Ref),
		ResourceType: ResourceTypePortalEmailTemplate,
		ResourceRef:  tpl.Ref,
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    p.portalChildDependencies(plan, tpl.Portal),
		Namespace:    parentNamespace,
	}

	ref := tpl.Portal
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: ref,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

func (p *Planner) planPortalEmailTemplateUpdate(
	parentNamespace string,
	tpl resources.PortalEmailTemplateResource,
	portalID string,
	portalRef string,
	portalName string,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	fields := map[string]any{
		FieldName: tpl.Name,
	}
	maps.Copy(fields, updateFields)

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalEmailTemplate, tpl.Ref),
		ResourceType:  ResourceTypePortalEmailTemplate,
		ResourceRef:   tpl.Ref,
		ResourceID:    tpl.GetKonnectID(),
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     p.portalChildDependencies(plan, tpl.Portal),
		Namespace:     parentNamespace,
	}

	ref := tpl.Portal
	if ref == "" {
		ref = portalRef
	}
	if ref != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: ref,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: ref,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

func (p *Planner) planPortalEmailTemplateDelete(
	parentNamespace string,
	portalRef string,
	portalID string,
	portalName string,
	current state.PortalEmailTemplate,
	plan *Plan,
) {
	ref := portalRef
	if ref == "" {
		ref = fmt.Sprintf("%s__email_template_%s", portalID, current.Name)
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalEmailTemplate, ref),
		ResourceType: ResourceTypePortalEmailTemplate,
		ResourceRef:  ref,
		ResourceID:   current.Name,
		Action:       ActionDelete,
		DependsOn:    p.portalChildDependencies(plan, portalRef),
		Namespace:    parentNamespace,
		Fields: map[string]any{
			FieldName: current.Name,
		},
	}

	if portalRef != "" || portalID != "" {
		change.Parent = &ParentInfo{
			Ref: portalRef,
			ID:  portalID,
		}
		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: portalRef,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

func (p *Planner) shouldUpdatePortalEmailTemplate(
	current *state.PortalEmailTemplate,
	desired resources.PortalEmailTemplateResource,
) (bool, map[string]any, map[string]FieldChange) {
	updates := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	if current == nil {
		return true, updates, changedFields
	}

	if desired.EnabledSet && desired.Enabled != nil && current.Enabled != *desired.Enabled {
		updates[FieldEnabled] = *desired.Enabled
		changedFields[FieldEnabled] = FieldChange{
			Old: current.Enabled,
			New: *desired.Enabled,
		}
	}

	if desired.ContentSet {
		if desired.Content == nil {
			if current.Content != nil {
				updates[FieldContent] = nil
				changedFields[FieldContent] = FieldChange{
					Old: map[string]any{
						"subject":      current.Content.Subject,
						FieldTitle:     current.Content.Title,
						"body":         current.Content.Body,
						"button_label": current.Content.ButtonLabel,
					},
					New: nil,
				}
			}
		} else {
			contentUpdates := make(map[string]any)
			contentOldValues := make(map[string]any)
			if desired.Content.SubjectSet {
				currentVal := ""
				if current.Content != nil && current.Content.Subject != nil {
					currentVal = *current.Content.Subject
				}
				if desired.Content.Subject == nil {
					if currentVal != "" {
						contentUpdates["subject"] = nil
						contentOldValues["subject"] = currentVal
					}
				} else if currentVal != *desired.Content.Subject {
					contentUpdates["subject"] = *desired.Content.Subject
					contentOldValues["subject"] = currentVal
				}
			}
			if desired.Content.TitleSet {
				currentVal := ""
				if current.Content != nil && current.Content.Title != nil {
					currentVal = *current.Content.Title
				}
				if desired.Content.Title == nil {
					if currentVal != "" {
						contentUpdates[FieldTitle] = nil
						contentOldValues[FieldTitle] = currentVal
					}
				} else if currentVal != *desired.Content.Title {
					contentUpdates[FieldTitle] = *desired.Content.Title
					contentOldValues[FieldTitle] = currentVal
				}
			}
			if desired.Content.BodySet {
				currentVal := ""
				if current.Content != nil && current.Content.Body != nil {
					currentVal = *current.Content.Body
				}
				if desired.Content.Body == nil {
					if currentVal != "" {
						contentUpdates["body"] = nil
						contentOldValues["body"] = currentVal
					}
				} else if currentVal != *desired.Content.Body {
					contentUpdates["body"] = *desired.Content.Body
					contentOldValues["body"] = currentVal
				}
			}
			if desired.Content.ButtonLabelSet {
				currentVal := ""
				if current.Content != nil && current.Content.ButtonLabel != nil {
					currentVal = *current.Content.ButtonLabel
				}
				if desired.Content.ButtonLabel == nil {
					if currentVal != "" {
						contentUpdates["button_label"] = nil
						contentOldValues["button_label"] = currentVal
					}
				} else if currentVal != *desired.Content.ButtonLabel {
					contentUpdates["button_label"] = *desired.Content.ButtonLabel
					contentOldValues["button_label"] = currentVal
				}
			}

			if len(contentUpdates) > 0 {
				updates[FieldContent] = contentUpdates
				changedFields[FieldContent] = FieldChange{
					Old: contentOldValues,
					New: contentUpdates,
				}
			}
		}
	}

	return len(updates) > 0, updates, changedFields
}

func (p *Planner) buildPortalEmailTemplateFields(tpl resources.PortalEmailTemplateResource) map[string]any {
	fields := map[string]any{
		FieldName: tpl.Name,
	}

	if tpl.EnabledSet && tpl.Enabled != nil {
		fields[FieldEnabled] = *tpl.Enabled
	}

	contentSet := tpl.ContentSet || tpl.Content != nil
	if contentSet {
		if tpl.Content == nil {
			fields[FieldContent] = nil
		} else {
			contentFields := make(map[string]any)
			if tpl.Content.SubjectSet || tpl.Content.Subject != nil {
				contentFields["subject"] = tpl.Content.Subject
			}
			if tpl.Content.TitleSet || tpl.Content.Title != nil {
				contentFields[FieldTitle] = tpl.Content.Title
			}
			if tpl.Content.BodySet || tpl.Content.Body != nil {
				contentFields["body"] = tpl.Content.Body
			}
			if tpl.Content.ButtonLabelSet || tpl.Content.ButtonLabel != nil {
				contentFields["button_label"] = tpl.Content.ButtonLabel
			}
			if len(contentFields) > 0 {
				fields[FieldContent] = contentFields
			}
		}
	}

	return fields
}

func (p *Planner) buildPortalEmailConfigFields(cfg resources.PortalEmailConfigResource) map[string]any {
	fields := map[string]any{}

	setField := func(set bool, key string, value *string) {
		if !set {
			return
		}
		if value == nil {
			fields[key] = nil
			return
		}
		fields[key] = *value
	}

	setField(cfg.DomainNameSet, "domain_name", cfg.DomainName)
	setField(cfg.FromNameSet, "from_name", cfg.FromName)
	setField(cfg.FromEmailSet, "from_email", cfg.FromEmail)
	setField(cfg.ReplyToEmailSet, "reply_to_email", cfg.ReplyToEmail)

	return fields
}

func (p *Planner) desiredPortalCustomDomainSSLConfig(
	domain resources.PortalCustomDomainResource,
) (string, bool) {
	switch {
	case domain.Ssl.CustomCertificate != nil:
		skip := false
		if value := domain.Ssl.CustomCertificate.GetSkipCaCheck(); value != nil {
			skip = *value
		}
		return strings.ToLower(domain.Ssl.CustomCertificate.GetDomainVerificationMethod()), skip
	case domain.Ssl.HTTP != nil:
		return strings.ToLower(domain.Ssl.HTTP.GetDomainVerificationMethod()), false
	default:
		return "", false
	}
}

func boolValue(ptr *bool) bool {
	if ptr == nil {
		return false
	}
	return *ptr
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))

	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

// Portal Page planning

func (p *Planner) planPortalPagesChanges(
	ctx context.Context, parentNamespace string, portalID string, portalRef string,
	desired []resources.PortalPageResource, plan *Plan,
) error {
	// Delete mode is handled at the parent portal planner level and should not
	// perform child-level create/update/delete diffing.
	if plan.Metadata.Mode == PlanModeDelete {
		return nil
	}

	// Fetch existing pages for this portal
	existingPages := make([]state.PortalPage, 0)
	if portalID != "" {
		pages, err := p.client.ListManagedPortalPages(ctx, portalID)
		if err != nil {
			// If portal page API is not configured, skip processing
			// This happens in tests or when portal pages feature is not available
			if state.IsAPIClientError(err) {
				// In sync mode with no desired pages, this is OK - nothing to delete
				if plan.Metadata.Mode == PlanModeSync && len(desired) == 0 {
					return nil
				}
				// But if there are desired pages, we need the API
				if len(desired) > 0 {
					return fmt.Errorf("failed to list portal pages: %w", err)
				}
				return nil
			}
			// If portal doesn't exist yet, that's ok - we'll create pages after portal is created
			if !strings.Contains(err.Error(), "not found") {
				return fmt.Errorf("failed to list portal pages: %w", err)
			}
		} else {
			existingPages = pages
		}
	}

	// Build a map from full slug path to page for matching.
	existingByPath := indexPortalPagesByPath(existingPages)

	// Note: We don't have refs for existing pages, so we match by full slug paths

	// Process desired pages
	for _, desiredPage := range desired {
		if plan.HasChange(ResourceTypePortalPage, desiredPage.GetRef()) {
			continue
		}
		fullPath := p.desiredPortalPagePath(desiredPage, desired)

		// Check if page exists by full path
		existingPage, exists := existingByPath[fullPath]

		if !exists {
			// CREATE new page
			p.planPortalPageCreate(parentNamespace, desiredPage, portalRef, portalID, plan)
		} else {
			// Check if UPDATE is needed - must fetch full content first
			if portalID != "" && existingPage.ID != "" {
				fullPage, err := p.client.GetPortalPage(ctx, portalID, existingPage.ID)
				if err != nil {
					return fmt.Errorf("failed to fetch portal page %s for comparison: %w", existingPage.ID, err)
				}

				needsUpdate, updateFields, changedFields := p.shouldUpdatePortalPage(fullPage, desiredPage)
				if needsUpdate {
					p.planPortalPageUpdate(
						parentNamespace,
						existingPage,
						desiredPage,
						portalRef,
						portalID,
						updateFields,
						changedFields,
						plan,
					)
				}
			}
		}
	}

	// In sync mode, delete pages absent from the desired in-scope collection.
	if plan.Metadata.Mode == PlanModeSync {
		// Build set of desired page paths
		desiredPaths := make(map[string]bool)
		for _, desiredPage := range desired {
			fullPath := p.desiredPortalPagePath(desiredPage, desired)
			desiredPaths[fullPath] = true
		}

		// Find pages to delete
		for path, existingPage := range existingByPath {
			if !desiredPaths[path] {
				p.planPortalPageDelete(
					parentNamespace,
					portalRef,
					portalID,
					resources.UnknownReferenceID,
					existingPage.ID,
					existingPage.Slug,
					plan,
				)
			}
		}
	}

	return nil
}

func indexPortalPagesByPath(pages []state.PortalPage) map[string]state.PortalPage {
	byID := make(map[string]state.PortalPage, len(pages))
	for _, page := range pages {
		byID[page.ID] = page
	}

	pathsByID := make(map[string]string, len(pages))
	var getPath func(string) string
	getPath = func(pageID string) string {
		if path, ok := pathsByID[pageID]; ok {
			return path
		}

		page, ok := byID[pageID]
		if !ok {
			return ""
		}

		slug := normalizePageSlug(page.Slug)
		if page.ParentPageID == "" {
			pathsByID[pageID] = slug
			return slug
		}

		parentPath := getPath(page.ParentPageID)
		if parentPath == "" {
			pathsByID[pageID] = slug
			return slug
		}

		path := parentPath + "/" + slug
		pathsByID[pageID] = path
		return path
	}

	byPath := make(map[string]state.PortalPage, len(pages))
	for _, page := range pages {
		if path := getPath(page.ID); path != "" {
			byPath[path] = page
		}
	}
	return byPath
}

func (p *Planner) desiredPortalPagePath(
	page resources.PortalPageResource,
	allPages []resources.PortalPageResource,
) string {
	slug := normalizePageSlug(page.Slug)
	if page.ParentPageRef == "" {
		return slug
	}
	if parentPath := p.buildParentPath(page.ParentPageRef, allPages); parentPath != "" {
		return parentPath + "/" + slug
	}
	return slug
}

func normalizePageSlug(slug string) string {
	if slug != "/" {
		return strings.TrimPrefix(slug, "/")
	}
	return slug
}

func (p *Planner) planExternalPortalPageDeletes(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalPageResource,
	plan *Plan,
) error {
	existingPages, err := p.client.ListManagedPortalPages(ctx, portalID)
	if err != nil {
		return fmt.Errorf("failed to list portal pages: %w", err)
	}
	existingByPath := indexPortalPagesByPath(existingPages)
	for _, desiredPage := range desired {
		if existingPage, ok := existingByPath[p.desiredPortalPagePath(desiredPage, desired)]; ok {
			p.planPortalPageDelete(
				parentNamespace,
				portalRef,
				portalID,
				desiredPage.GetRef(),
				existingPage.ID,
				existingPage.Slug,
				plan,
			)
		}
	}
	return nil
}

func (p *Planner) planPortalPageCreate(
	parentNamespace string, page resources.PortalPageResource, _ string, portalID string, plan *Plan,
) {
	fields := make(map[string]any)
	fields[FieldSlug] = page.Slug
	fields[FieldContent] = page.Content

	if page.Title != nil {
		fields[FieldTitle] = *page.Title
	}

	if page.Visibility != nil {
		fields[FieldVisibility] = string(*page.Visibility)
	}

	if page.Status != nil {
		fields[FieldStatus] = string(*page.Status)
	}

	if page.Description != nil {
		fields[FieldDescription] = *page.Description
	}

	if page.ParentPageID != nil {
		fields[FieldParentPageID] = *page.ParentPageID
	}

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if page.Portal != "" {
		// Find the change ID for the parent portal
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == page.Portal {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalPage, page.GetRef()),
		ResourceType: ResourceTypePortalPage,
		ResourceRef:  page.GetRef(),
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    dependencies,
		Namespace:    parentNamespace,
	}

	// Store parent portal reference
	if page.Portal != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == page.Portal {
				portalName = portal.Name
				break
			}
		}

		// Set Parent field for proper display and serialization
		change.Parent = &ParentInfo{
			Ref: page.Portal,
			ID:  portalID, // May be empty if portal doesn't exist yet
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: page.Portal,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
		// If we already know the Konnect portal ID, include it to avoid name lookup during execution
		if portalID != "" {
			ref := change.References[FieldPortalID]
			ref.ID = portalID
			change.References[FieldPortalID] = ref
		}
	}

	// Handle parent page reference
	if page.ParentPageRef != "" {
		// Add dependency on parent page
		for _, depChange := range plan.Changes {
			if depChange.ResourceType == ResourceTypePortalPage && depChange.ResourceRef == page.ParentPageRef {
				change.DependsOn = append(change.DependsOn, depChange.ID)
				break
			}
		}

		// Build parent path to help with resolution
		// Get all desired pages from the planner
		allPages := make([]resources.PortalPageResource, 0)
		for _, portal := range p.desiredPortals {
			if portal.Ref == page.Portal {
				allPages = append(allPages, portal.Pages...)
				break
			}
		}
		// Also include pages at root level
		allPages = append(allPages, p.desiredPortalPages...)

		parentPath := p.buildParentPath(page.ParentPageRef, allPages)

		// Store parent page reference for resolution
		if change.References == nil {
			change.References = make(map[string]ReferenceInfo)
		}
		change.References[FieldParentPageID] = ReferenceInfo{
			Ref: page.ParentPageRef,
			LookupFields: map[string]string{
				FieldParentPath: parentPath,
			},
		}
	}

	plan.AddChange(change)
}

// shouldUpdatePortalPage checks if a portal page needs updating
func (p *Planner) shouldUpdatePortalPage(
	current *state.PortalPage,
	desired resources.PortalPageResource,
) (bool, map[string]any, map[string]FieldChange) {
	updates := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	// Compare content (always present)
	if current.Content != desired.Content {
		updates[FieldContent] = desired.Content
		changedFields[FieldContent] = FieldChange{
			Old: current.Content,
			New: desired.Content,
		}
	}

	// Compare title if set
	if desired.Title != nil && current.Title != *desired.Title {
		updates[FieldTitle] = *desired.Title
		changedFields[FieldTitle] = FieldChange{
			Old: current.Title,
			New: *desired.Title,
		}
	}

	// Compare description if set
	if desired.Description != nil && current.Description != *desired.Description {
		updates[FieldDescription] = *desired.Description
		changedFields[FieldDescription] = FieldChange{
			Old: current.Description,
			New: *desired.Description,
		}
	}

	// Compare visibility if set
	if desired.Visibility != nil {
		desiredVis := string(*desired.Visibility)
		if current.Visibility != desiredVis {
			updates[FieldVisibility] = desiredVis
			changedFields[FieldVisibility] = FieldChange{
				Old: current.Visibility,
				New: desiredVis,
			}
		}
	}

	// Compare status if set
	if desired.Status != nil {
		desiredStatus := string(*desired.Status)
		if current.Status != desiredStatus {
			updates[FieldStatus] = desiredStatus
			changedFields[FieldStatus] = FieldChange{
				Old: current.Status,
				New: desiredStatus,
			}
		}
	}

	// Note: We don't update slug or parent_page_id as these would effectively be a different page

	return len(updates) > 0, updates, changedFields
}

// planPortalPageUpdate creates an UPDATE change for a portal page
func (p *Planner) planPortalPageUpdate(
	parentNamespace string,
	current state.PortalPage,
	desired resources.PortalPageResource,
	portalRef string,
	portalID string,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	fields := make(map[string]any)

	// Always include slug for identification
	fields[FieldSlug] = current.Slug

	// Add fields that need updating
	maps.Copy(fields, updateFields)

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if portalRef != "" {
		// Find the change ID for the parent portal
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == portalRef {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalPage, desired.GetRef()),
		ResourceType:  ResourceTypePortalPage,
		ResourceRef:   desired.GetRef(),
		ResourceID:    current.ID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     dependencies,
		Namespace:     parentNamespace,
	}

	// Store parent portal reference
	if portalRef != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == portalRef {
				portalName = portal.Name
				break
			}
		}

		// Set Parent field for proper display and serialization
		change.Parent = &ParentInfo{
			Ref: portalRef,
			ID:  portalID,
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: portalRef,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

// planPortalPageDelete creates a DELETE change for a portal page
func (p *Planner) planPortalPageDelete(
	parentNamespace string,
	portalRef string,
	portalID string,
	pageRef string,
	pageID string,
	slug string,
	plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalPage, pageID),
		ResourceType: ResourceTypePortalPage,
		ResourceRef:  pageRef,
		ResourceID:   pageID,
		ResourceMonikers: map[string]string{
			FieldSlug:       slug,
			"parent_portal": portalRef,
		},
		Parent:    &ParentInfo{Ref: portalRef, ID: portalID},
		Action:    ActionDelete,
		Fields:    map[string]any{FieldSlug: slug},
		DependsOn: []string{},
		Namespace: parentNamespace,
	}

	// Store parent portal reference
	if portalRef != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == portalRef {
				portalName = portal.Name
				break
			}
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: portalRef,
				ID:  portalID,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

// buildParentPath constructs the full slug path for a page ref
func (p *Planner) buildParentPath(pageRef string, allPages []resources.PortalPageResource) string {
	pathSegments := []string{}
	current := pageRef

	// Build path from bottom up
	for current != "" {
		found := false
		for _, page := range allPages {
			if page.GetRef() == current {
				pathSegments = append([]string{page.Slug}, pathSegments...)
				current = page.ParentPageRef
				found = true
				break
			}
		}
		if !found {
			break // Avoid infinite loop
		}
	}

	return strings.Join(pathSegments, "/")
}

// Portal Snippet planning

func (p *Planner) planPortalSnippetsChanges(
	ctx context.Context, parentNamespace string, portalID string, portalRef string,
	desired []resources.PortalSnippetResource, plan *Plan,
) error {
	// Fetch existing snippets for this portal
	existingSnippets := make(map[string]state.PortalSnippet)
	if portalID != "" {
		snippets, err := p.client.ListPortalSnippets(ctx, portalID)
		if err != nil {
			// If portal snippet API is not configured, skip processing
			if state.IsAPIClientError(err) {
				// In sync mode with no desired snippets, this is OK - nothing to delete
				if plan.Metadata.Mode == PlanModeSync && len(desired) == 0 {
					return nil
				}
				// But if there are desired snippets, we need the API
				if len(desired) > 0 {
					return fmt.Errorf("failed to list portal snippets: %w", err)
				}
				return nil
			}
			// If portal doesn't exist yet, that's ok - we'll create snippets after portal is created
			if !strings.Contains(err.Error(), "not found") {
				return fmt.Errorf("failed to list portal snippets: %w", err)
			}
		} else {
			// Build map by name for matching
			for _, snippet := range snippets {
				existingSnippets[snippet.Name] = snippet
			}
		}
	}

	return reconcileIndexedChildren(desired, existingSnippets,
		indexedChildOperations[resources.PortalSnippetResource, state.PortalSnippet]{
			key: func(snippet resources.PortalSnippetResource) (string, bool) {
				return snippet.Name, !plan.HasChange(ResourceTypePortalSnippet, snippet.GetRef())
			},
			create: func(snippet resources.PortalSnippetResource) error {
				p.planPortalSnippetCreate(parentNamespace, snippet, portalRef, portalID, plan)
				return nil
			},
			matched: func(desiredSnippet resources.PortalSnippetResource, existingSnippet state.PortalSnippet) error {
				// Check if UPDATE is needed - must fetch full content first
				if portalID != "" && existingSnippet.ID != "" {
					fullSnippet, err := p.client.GetPortalSnippet(ctx, portalID, existingSnippet.ID)
					if err != nil {
						return fmt.Errorf(
							"failed to fetch portal snippet %s for comparison: %w",
							existingSnippet.ID,
							err,
						)
					}

					needsUpdate, updateFields, changedFields := p.shouldUpdatePortalSnippet(fullSnippet, desiredSnippet)
					if needsUpdate {
						p.planPortalSnippetUpdate(
							parentNamespace,
							existingSnippet,
							desiredSnippet,
							portalRef,
							updateFields,
							changedFields,
							plan,
						)
					}
				}
				return nil
			},
			remove: func(_ string, snippet state.PortalSnippet) {
				p.planPortalSnippetDelete(parentNamespace, portalRef, portalID, snippet, plan)
			},
		}, plan.Metadata.Mode == PlanModeSync)
}

func (p *Planner) planPortalSnippetDelete(
	parentNamespace string, portalRef string, portalID string, snippet state.PortalSnippet, plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalSnippet, snippet.Name),
		ResourceType: ResourceTypePortalSnippet,
		ResourceRef:  snippet.Name,
		ResourceID:   snippet.ID,
		Action:       ActionDelete,
		Fields:       map[string]any{FieldName: snippet.Name},
		Namespace:    parentNamespace,
	}

	// Store parent portal reference
	if portalRef != "" {
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == portalRef {
				portalName = portal.Name
				break
			}
		}

		if portalID != "" {
			change.Parent = &ParentInfo{
				Ref: portalRef,
				ID:  portalID,
			}
		} else {
			change.References = map[string]ReferenceInfo{
				FieldPortalID: {
					Ref: portalRef,
					LookupFields: map[string]string{
						FieldName: portalName,
					},
				},
			}
		}
	}

	plan.AddChange(change)
}

func (p *Planner) planPortalSnippetCreate(
	parentNamespace string, snippet resources.PortalSnippetResource, _ string, portalID string, plan *Plan,
) {
	fields := make(map[string]any)
	fields[FieldName] = snippet.Name
	fields[FieldContent] = snippet.Content

	// Include optional fields if present
	if snippet.Title != nil {
		fields[FieldTitle] = *snippet.Title
	}
	if snippet.Visibility != nil {
		fields[FieldVisibility] = string(*snippet.Visibility)
	}
	if snippet.Status != nil {
		fields[FieldStatus] = string(*snippet.Status)
	}
	if snippet.Description != nil {
		fields[FieldDescription] = *snippet.Description
	}

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if snippet.Portal != "" {
		// Find the change ID for the parent portal
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == snippet.Portal {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalSnippet, snippet.GetRef()),
		ResourceType: ResourceTypePortalSnippet,
		ResourceRef:  snippet.GetRef(),
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    dependencies,
		Namespace:    parentNamespace,
	}

	// Store parent portal reference
	if snippet.Portal != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == snippet.Portal {
				portalName = portal.Name
				break
			}
		}

		// Set Parent field for proper display and serialization
		change.Parent = &ParentInfo{
			Ref: snippet.Portal,
			ID:  portalID, // May be empty if portal ID is not known yet
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: snippet.Portal,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
		// If we already know the Konnect portal ID, include it to avoid name lookup during execution
		if portalID != "" {
			ref := change.References[FieldPortalID]
			ref.ID = portalID
			change.References[FieldPortalID] = ref
		}
	}

	plan.AddChange(change)
} // shouldUpdatePortalSnippet checks if a portal snippet needs updating

func (p *Planner) shouldUpdatePortalSnippet(
	current *state.PortalSnippet,
	desired resources.PortalSnippetResource,
) (bool, map[string]any, map[string]FieldChange) {
	updates := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	// Compare content (always present)
	if current.Content != desired.Content {
		updates[FieldContent] = desired.Content
		changedFields[FieldContent] = FieldChange{
			Old: current.Content,
			New: desired.Content,
		}
	}

	// Compare title if set
	if desired.Title != nil && current.Title != *desired.Title {
		updates[FieldTitle] = *desired.Title
		changedFields[FieldTitle] = FieldChange{
			Old: current.Title,
			New: *desired.Title,
		}
	}

	// Compare description if set
	if desired.Description != nil && current.Description != *desired.Description {
		updates[FieldDescription] = *desired.Description
		changedFields[FieldDescription] = FieldChange{
			Old: current.Description,
			New: *desired.Description,
		}
	}

	// Compare visibility if set
	if desired.Visibility != nil {
		desiredVis := string(*desired.Visibility)
		if current.Visibility != desiredVis {
			updates[FieldVisibility] = desiredVis
			changedFields[FieldVisibility] = FieldChange{
				Old: current.Visibility,
				New: desiredVis,
			}
		}
	}

	// Compare status if set
	if desired.Status != nil {
		desiredStatus := string(*desired.Status)
		if current.Status != desiredStatus {
			updates[FieldStatus] = desiredStatus
			changedFields[FieldStatus] = FieldChange{
				Old: current.Status,
				New: desiredStatus,
			}
		}
	}

	// Note: We don't update name as that's the identifier

	return len(updates) > 0, updates, changedFields
}

// planPortalSnippetUpdate creates an UPDATE change for a portal snippet
func (p *Planner) planPortalSnippetUpdate(
	parentNamespace string,
	current state.PortalSnippet,
	desired resources.PortalSnippetResource,
	portalRef string,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	fields := make(map[string]any)

	// Always include name for identification
	fields[FieldName] = current.Name

	// Add fields that need updating
	maps.Copy(fields, updateFields)

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if portalRef != "" {
		// Find the change ID for the parent portal
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == portalRef {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalSnippet, desired.GetRef()),
		ResourceType:  ResourceTypePortalSnippet,
		ResourceRef:   desired.GetRef(),
		ResourceID:    current.ID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     dependencies,
		Namespace:     parentNamespace,
	}

	// Store parent portal reference
	if portalRef != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == portalRef {
				portalName = portal.Name
				break
			}
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: portalRef,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)
}

// Portal Team planning

func (p *Planner) planPortalTeamsChanges(
	ctx context.Context, parentNamespace string, portalID string, portalRef string,
	desired []resources.PortalTeamResource, plan *Plan,
) error {
	if p.logger != nil {
		p.logger.Debug("Planning portal team changes",
			slog.String("portal_ref", portalRef),
			slog.String("namespace", parentNamespace),
			slog.Int("desired_count", len(desired)))
	}

	// Fetch existing teams for this portal
	existingTeams := make(map[string]state.PortalTeam)
	if portalID != "" {
		teams, err := p.listPortalTeams(ctx, portalID)
		if err != nil {
			// Skip an unconfigured client only when no teams are declared.
			if state.IsAPIClientError(err) && len(desired) == 0 {
				return nil
			}
			return fmt.Errorf("failed to list existing portal teams for portal %s: %w", portalID, err)
		}
		for _, team := range teams {
			existingTeams[team.Name] = team
		}
	}

	if p.logger != nil {
		p.logger.Debug("Fetched existing portal teams",
			slog.String("portal_ref", portalRef),
			slog.Int("existing_count", len(existingTeams)))
	}

	// Check for duplicate team names in desired state
	nameCount := make(map[string]int)
	for _, team := range desired {
		nameCount[team.Name]++
	}
	for name, count := range nameCount {
		if count > 1 {
			return fmt.Errorf(
				"duplicate team name %q found in portal %q: team names must be unique within a portal",
				name, portalRef,
			)
		}
	}

	// Check for duplicate team names in existing teams
	if len(existingTeams) > 0 {
		existingNameCount := make(map[string]int)
		for _, team := range existingTeams {
			existingNameCount[team.Name]++
		}
		for name, count := range existingNameCount {
			if count > 1 {
				return fmt.Errorf(
					"multiple existing teams found with name %q in portal %q: cannot manage teams with duplicate names",
					name, portalRef,
				)
			}
		}
	}

	return reconcileIndexedChildren(desired, existingTeams,
		indexedChildOperations[resources.PortalTeamResource, state.PortalTeam]{
			key: func(team resources.PortalTeamResource) (string, bool) {
				return team.Name, !plan.HasChange(ResourceTypePortalTeam, team.GetRef())
			},
			create: func(team resources.PortalTeamResource) error {
				p.planPortalTeamCreate(parentNamespace, team, portalID, plan)
				return nil
			},
			matched: func(desiredTeam resources.PortalTeamResource, existingTeam state.PortalTeam) error {
				if shouldUpdate, updateFields, changedFields := p.shouldUpdatePortalTeam(existingTeam, desiredTeam); shouldUpdate {
					p.planPortalTeamUpdate(
						parentNamespace,
						existingTeam,
						desiredTeam,
						portalRef,
						updateFields,
						changedFields,
						plan,
					)
				}
				return nil
			},
			remove: func(_ string, team state.PortalTeam) {
				p.planPortalTeamDelete(parentNamespace, portalRef, portalID, team, plan)
			},
		}, plan.Metadata.Mode == PlanModeSync)
}

func (p *Planner) planPortalTeamCreate(
	parentNamespace string, team resources.PortalTeamResource, portalID string, plan *Plan,
) {
	if p.logger != nil {
		p.logger.Debug("Plan portal team create",
			slog.String("team_ref", team.GetRef()),
			slog.String("portal_ref", team.Portal),
			slog.String("namespace", parentNamespace),
			slog.String("portal_id", portalID))
	}

	fields := make(map[string]any)
	fields[FieldName] = team.Name
	if team.Description != nil {
		fields[FieldDescription] = *team.Description
	}
	if team.CanOwnApplications != nil {
		fields[FieldCanOwnApplications] = *team.CanOwnApplications
	}

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if team.Portal != "" {
		// Find the change ID for the parent portal if it's being created
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == team.Portal {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalTeam, team.GetRef()),
		ResourceType: ResourceTypePortalTeam,
		ResourceRef:  team.GetRef(),
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    dependencies,
		Namespace:    parentNamespace,
	}

	// Store parent portal reference
	if team.Portal != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == team.Portal {
				portalName = portal.Name
				break
			}
		}

		if portalID != "" {
			change.Parent = &ParentInfo{
				Ref: team.Portal,
				ID:  portalID,
			}
		} else {
			change.References = map[string]ReferenceInfo{
				FieldPortalID: {
					Ref: team.Portal,
					LookupFields: map[string]string{
						FieldName: portalName,
					},
				},
			}
		}
	}

	plan.AddChange(change)

	if p.logger != nil {
		p.logger.Debug("Queued portal team create change",
			slog.String("change_id", change.ID),
			slog.String("team_ref", team.GetRef()),
			slog.String("portal_ref", team.Portal))
	}
}

// Portal Team Group Mapping planning

func (p *Planner) planPortalTeamGroupMappingsChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	desired []resources.PortalTeamGroupMappingResource,
	plan *Plan,
) error {
	if len(desired) == 0 {
		return nil
	}

	existingTeamsByName := make(map[string]state.PortalTeam)
	if portalID != "" {
		teams, err := p.listPortalTeams(ctx, portalID)
		if err != nil {
			return fmt.Errorf("failed to list existing portal teams for portal %s: %w", portalID, err)
		}
		for _, team := range teams {
			existingTeamsByName[team.Name] = team
		}
	}

	existingMappings := make(map[string]state.PortalTeamGroupMapping)
	if portalID != "" {
		mappings, err := p.listPortalTeamGroupMappings(ctx, portalID)
		if err != nil {
			if state.IsAPIClientError(err) {
				return nil
			}
			p.logger.Debug("Unable to verify portal team group mappings; planning updates",
				slog.String("portal_ref", portalRef),
				slog.Any("error", err))
		}
		for _, mapping := range mappings {
			existingMappings[mapping.TeamID] = mapping
		}
	}

	for _, mapping := range desired {
		mapping.Team = resources.NormalizeResourceRef(mapping.Team)
		if plan.HasChange(ResourceTypePortalTeamGroupMapping, mapping.GetRef()) {
			continue
		}

		teamID, teamName := p.resolvePortalTeamForMapping(mapping, portalRef, existingTeamsByName)
		current, hasCurrent := existingMappings[teamID]
		if teamID == "" {
			hasCurrent = false
		}

		if hasCurrent && sameStringSet(current.Groups, mapping.Groups) {
			continue
		}

		changedFields := map[string]FieldChange{
			FieldGroups: {
				Old: nil,
				New: cloneStringSlicePreserveEmpty(mapping.Groups),
			},
		}
		if hasCurrent {
			changedFields[FieldGroups] = FieldChange{
				Old: cloneStringSlicePreserveEmpty(current.Groups),
				New: cloneStringSlicePreserveEmpty(mapping.Groups),
			}
		}

		p.planPortalTeamGroupMappingUpdate(
			ctx,
			parentNamespace,
			portalID,
			portalRef,
			teamID,
			teamName,
			mapping,
			changedFields,
			plan,
		)
	}

	return nil
}

func (p *Planner) resolvePortalTeamForMapping(
	mapping resources.PortalTeamGroupMappingResource,
	portalRef string,
	existingTeamsByName map[string]state.PortalTeam,
) (string, string) {
	for _, team := range p.desiredPortalTeams {
		if resources.NormalizeResourceRef(team.Portal) == portalRef && team.Ref == mapping.Team {
			if existing, ok := existingTeamsByName[team.Name]; ok {
				return existing.ID, team.Name
			}
			return "", team.Name
		}
	}
	if existing, ok := existingTeamsByName[mapping.Team]; ok {
		return existing.ID, existing.Name
	}
	return "", mapping.Team
}

func (p *Planner) planPortalTeamGroupMappingUpdate(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	teamID string,
	teamName string,
	mapping resources.PortalTeamGroupMappingResource,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	fields := map[string]any{
		FieldGroups: cloneStringSlicePreserveEmpty(mapping.Groups),
	}

	dependencies := findPortalTeamGroupMappingDependencies(plan, portalRef, mapping.Team)
	references := make(map[string]ReferenceInfo)
	if portalRef != "" {
		references[FieldPortalID] = ReferenceInfo{
			Ref:          portalRef,
			ID:           portalID,
			LookupFields: map[string]string{FieldName: p.portalLookupName(portalRef)},
		}
	}
	references[FieldTeamID] = ReferenceInfo{
		Ref:          mapping.Team,
		ID:           teamID,
		LookupFields: map[string]string{FieldName: teamName},
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalTeamGroupMapping, mapping.GetRef()),
		ResourceType:  ResourceTypePortalTeamGroupMapping,
		ResourceRef:   mapping.GetRef(),
		ResourceID:    teamID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		References:    references,
		DependsOn:     dependencies,
		Namespace:     parentNamespace,
	}
	if portalRef != "" {
		change.Parent = &ParentInfo{Ref: portalRef, ID: portalID}
	}

	plan.AddChange(change)
	p.addPortalTeamGroupMappingIDPWarning(ctx, portalID, portalRef, change.ID, plan)
}

func findPortalTeamGroupMappingDependencies(plan *Plan, portalRef string, teamRef string) []string {
	var dependencies []string
	if portalRef != "" {
		dependencies = append(dependencies, findChangeID(plan, ResourceTypePortal, portalRef))
	}
	dependencies = append(dependencies, findChangeID(plan, ResourceTypePortalTeam, teamRef))
	for _, change := range plan.Changes {
		switch change.ResourceType {
		case ResourceTypePortalIdentityProvider:
		case ResourceTypePortalAuthSettings:
		default:
			continue
		}
		if change.Parent != nil && change.Parent.Ref == portalRef {
			dependencies = append(dependencies, change.ID)
			continue
		}
		if ref, ok := change.References[FieldPortalID]; ok && ref.Ref == portalRef {
			dependencies = append(dependencies, change.ID)
		}
	}
	return compactStrings(dependencies)
}

func findEnabledPortalIdentityProviderDependencies(plan *Plan, portalRef string) []string {
	var dependencies []string
	for _, change := range plan.Changes {
		if change.ResourceType != ResourceTypePortalIdentityProvider {
			continue
		}
		enabled, ok := change.Fields[FieldEnabled].(bool)
		if !ok || !enabled {
			continue
		}
		if providerType, ok := change.Fields[FieldType].(string); ok &&
			providerType != string(kkComps.IdentityProviderTypeOidc) &&
			providerType != string(kkComps.IdentityProviderTypeSaml) {
			continue
		}
		if change.Parent != nil && change.Parent.Ref == portalRef {
			dependencies = append(dependencies, change.ID)
			continue
		}
		if ref, ok := change.References[FieldPortalID]; ok && ref.Ref == portalRef {
			dependencies = append(dependencies, change.ID)
		}
	}
	return compactStrings(dependencies)
}

func (p *Planner) addPortalTeamGroupMappingIDPWarning(
	ctx context.Context,
	portalID string,
	portalRef string,
	changeID string,
	plan *Plan,
) {
	for _, provider := range p.desiredPortalIdentityProviders {
		if resources.NormalizeResourceRef(provider.Portal) != portalRef ||
			provider.Enabled == nil || !*provider.Enabled || provider.Type == nil {
			continue
		}
		if *provider.Type == kkComps.IdentityProviderTypeOidc || *provider.Type == kkComps.IdentityProviderTypeSaml {
			return
		}
	}

	if portalID != "" {
		providers, err := p.listPortalIdentityProviders(ctx, portalID)
		if err == nil {
			for _, provider := range providers {
				if provider.Enabled == nil || !*provider.Enabled {
					continue
				}
				if provider.Type == kkComps.IdentityProviderTypeOidc ||
					provider.Type == kkComps.IdentityProviderTypeSaml {
					return
				}
			}
		}
	}

	plan.AddWarning(
		changeID,
		fmt.Sprintf(
			"portal_team_group_mapping for portal %q may be rejected by Konnect unless an OIDC or SAML "+
				"identity provider is configured and enabled",
			portalRef,
		),
	)
}

func (p *Planner) portalLookupName(portalRef string) string {
	for _, portal := range p.desiredPortals {
		if portal.Ref == portalRef {
			return portal.Name
		}
	}
	return portalRef
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	left := append([]string(nil), a...)
	right := append([]string(nil), b...)
	slices.Sort(left)
	slices.Sort(right)
	return slices.Equal(left, right)
}

func cloneStringSlicePreserveEmpty(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}

func compactStrings(values []string) []string {
	compacted := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		compacted = append(compacted, value)
	}
	return compacted
}

func (p *Planner) shouldUpdatePortalTeam(
	current state.PortalTeam, desired resources.PortalTeamResource,
) (bool, map[string]any, map[string]FieldChange) {
	updateFields := make(map[string]any)
	changedFields := make(map[string]FieldChange)

	// Name is the identifier; description and can_own_applications can be updated.
	desiredDesc := ""
	if desired.Description != nil {
		desiredDesc = *desired.Description
	}

	if current.Description != desiredDesc {
		updateFields[FieldDescription] = desiredDesc
		changedFields[FieldDescription] = FieldChange{
			Old: current.Description,
			New: desiredDesc,
		}
	}

	if desired.CanOwnApplications != nil {
		currentCanOwnApplications := false
		if current.CanOwnApplications != nil {
			currentCanOwnApplications = *current.CanOwnApplications
		}

		if current.CanOwnApplications == nil || currentCanOwnApplications != *desired.CanOwnApplications {
			updateFields[FieldCanOwnApplications] = *desired.CanOwnApplications
			changedFields[FieldCanOwnApplications] = FieldChange{
				Old: current.CanOwnApplications,
				New: *desired.CanOwnApplications,
			}
		}
	}

	return len(updateFields) > 0, updateFields, changedFields
}

// planPortalTeamUpdate creates an UPDATE change for a portal team
func (p *Planner) planPortalTeamUpdate(
	parentNamespace string,
	current state.PortalTeam,
	desired resources.PortalTeamResource,
	portalRef string,
	updateFields map[string]any,
	changedFields map[string]FieldChange,
	plan *Plan,
) {
	fields := make(map[string]any)
	maps.Copy(fields, updateFields)

	// Determine dependencies - depends on parent portal
	var dependencies []string
	if portalRef != "" {
		// Find the change ID for the parent portal
		for _, change := range plan.Changes {
			if change.ResourceType == ResourceTypePortal && change.ResourceRef == portalRef {
				dependencies = append(dependencies, change.ID)
				break
			}
		}
	}

	change := PlannedChange{
		ID:            p.nextChangeID(ActionUpdate, ResourceTypePortalTeam, desired.GetRef()),
		ResourceType:  ResourceTypePortalTeam,
		ResourceRef:   desired.GetRef(),
		ResourceID:    current.ID,
		Action:        ActionUpdate,
		Fields:        fields,
		ChangedFields: changedFields,
		DependsOn:     dependencies,
		Namespace:     parentNamespace,
	}

	// Store parent portal reference
	if portalRef != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == portalRef {
				portalName = portal.Name
				break
			}
		}

		change.References = map[string]ReferenceInfo{
			FieldPortalID: {
				Ref: portalRef,
				LookupFields: map[string]string{
					FieldName: portalName,
				},
			},
		}
	}

	plan.AddChange(change)

	if p.logger != nil {
		p.logger.Debug("Queued portal team update change",
			slog.String("change_id", change.ID),
			slog.String("team_ref", desired.GetRef()),
			slog.String("portal_ref", portalRef),
			slog.Any("fields", fields))
	}
}

func (p *Planner) planPortalTeamDelete(
	parentNamespace string, portalRef string, portalID string, team state.PortalTeam, plan *Plan,
) {
	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalTeam, team.Name),
		ResourceType: ResourceTypePortalTeam,
		ResourceRef:  team.Name,
		ResourceID:   team.ID,
		Action:       ActionDelete,
		Fields:       map[string]any{FieldName: team.Name},
		Namespace:    parentNamespace,
	}

	// Store parent portal reference
	if portalRef != "" {
		// Find the portal in desiredPortals to get its name
		var portalName string
		for _, portal := range p.desiredPortals {
			if portal.Ref == portalRef {
				portalName = portal.Name
				break
			}
		}

		if portalID != "" {
			change.Parent = &ParentInfo{
				Ref: portalRef,
				ID:  portalID,
			}
		} else {
			change.References = map[string]ReferenceInfo{
				FieldPortalID: {
					Ref: portalRef,
					LookupFields: map[string]string{
						FieldName: portalName,
					},
				},
			}
		}
	}

	plan.AddChange(change)

	if p.logger != nil {
		p.logger.Debug("Queued portal team delete change",
			slog.String("change_id", change.ID),
			slog.String("team_name", team.Name),
			slog.String("portal_ref", portalRef),
			slog.String("resource_id", team.ID))
	}
}

// Portal Team Role planning

func (p *Planner) planPortalTeamRolesChanges(
	ctx context.Context,
	parentNamespace string,
	portalID string,
	portalRef string,
	portalName string,
	plan *Plan,
) error {
	if p.logger != nil {
		p.logger.Debug("Planning portal team role changes",
			slog.String("portal_ref", portalRef),
			slog.String("namespace", parentNamespace))
	}

	rolesByTeam := make(map[string][]resources.PortalTeamRoleResource)
	for _, role := range p.desiredPortalTeamRoles {
		role.Portal = resources.NormalizeResourceRef(role.Portal)
		role.Team = resources.NormalizeResourceRef(role.Team)
		if role.Portal == portalRef {
			rolesByTeam[role.Team] = append(rolesByTeam[role.Team], role)
		}
	}

	if len(rolesByTeam) == 0 {
		return nil
	}

	teamByRef := make(map[string]*resources.PortalTeamResource)
	for i := range p.desiredPortalTeams {
		team := p.desiredPortalTeams[i]
		team.Portal = resources.NormalizeResourceRef(team.Portal)
		if team.Portal == portalRef {
			teamByRef[team.Ref] = &team
		}
	}

	if plan.Metadata.Mode == PlanModeSync {
		for teamRef := range teamByRef {
			if _, ok := rolesByTeam[teamRef]; !ok {
				rolesByTeam[teamRef] = []resources.PortalTeamRoleResource{}
			}
		}
	}

	existingTeamsByName := make(map[string]state.PortalTeam)
	if portalID != "" {
		teams, err := p.listPortalTeams(ctx, portalID)
		if err != nil {
			return fmt.Errorf("failed to list existing portal teams for portal %s: %w", portalID, err)
		}
		for _, team := range teams {
			existingTeamsByName[team.Name] = team
		}
	}

	existingRolesCache := make(map[string]map[string]state.PortalTeamRole)
	teamsDeleted := make(map[string]bool)
	for _, change := range plan.Changes {
		if change.ResourceType == ResourceTypePortalTeam && change.ResourceRef != "" && change.Action == ActionDelete {
			teamsDeleted[change.ResourceRef] = true
		}
	}

	for teamRef, desiredRoles := range rolesByTeam {
		if teamsDeleted[teamRef] {
			continue
		}

		// Build an entity ID for comparison that resolves any ref placeholders
		resolveEntityID := func(entityID string) string {
			if p.resources == nil || !tags.IsRefPlaceholder(entityID) {
				return entityID
			}

			ref, field, ok := tags.ParseRefPlaceholder(entityID)
			if !ok || (field != "" && field != FieldID && field != "ID") {
				return entityID
			}

			if api := p.resources.GetAPIByRef(ref); api != nil && api.GetKonnectID() != "" {
				return api.GetKonnectID()
			}

			return entityID
		}

		teamName := ""
		if team, ok := teamByRef[teamRef]; ok {
			teamName = team.Name
		}

		teamID := ""
		if teamName != "" {
			if existingTeam, ok := existingTeamsByName[teamName]; ok {
				teamID = existingTeam.ID
			}
		}

		existingRoles := make(map[string]state.PortalTeamRole)
		if teamID != "" {
			if cached, ok := existingRolesCache[teamID]; ok {
				existingRoles = cached
			} else {
				roles, err := p.client.ListPortalTeamRoles(ctx, portalID, teamID)
				if err != nil {
					return fmt.Errorf("failed to list portal team roles for team %s: %w", teamID, err)
				}
				for _, role := range roles {
					key := buildPortalTeamRoleKey(role.RoleName, role.EntityID, role.EntityTypeName, role.EntityRegion)
					existingRoles[key] = role
				}
				existingRolesCache[teamID] = existingRoles
			}
		}

		err := reconcileRoleAssignments(desiredRoles, existingRoles,
			roleAssignmentOperations[resources.PortalTeamRoleResource, state.PortalTeamRole]{
				key: func(role resources.PortalTeamRoleResource) string {
					return buildPortalTeamRoleKey(
						role.RoleName,
						resolveEntityID(role.EntityID),
						role.EntityTypeName,
						role.EntityRegion,
					)
				},
				duplicate: func(key string) error {
					return fmt.Errorf("duplicate portal team role assignment %q for team %q", key, teamRef)
				},
				create: func(role resources.PortalTeamRoleResource) {
					p.planPortalTeamRoleCreate(
						parentNamespace,
						portalRef,
						portalName,
						portalID,
						teamRef,
						teamName,
						teamID,
						findChangeID(plan, ResourceTypePortalTeam, teamRef),
						role,
						plan,
					)
				},
				remove: func(existingRole state.PortalTeamRole) {
					p.planPortalTeamRoleDelete(
						parentNamespace,
						portalRef,
						portalName,
						portalID,
						teamRef,
						teamName,
						teamID,
						existingRole,
						plan,
					)
				},
			}, plan.Metadata.Mode == PlanModeSync && teamID != "")
		if err != nil {
			return err
		}
	}

	return nil
}

func (p *Planner) planPortalTeamRoleCreate(
	parentNamespace string,
	portalRef string,
	portalName string,
	portalID string,
	teamRef string,
	teamName string,
	teamID string,
	teamChangeID string,
	role resources.PortalTeamRoleResource,
	plan *Plan,
) {
	fields := map[string]any{
		FieldRoleName:       role.RoleName,
		FieldEntityID:       role.EntityID,
		FieldEntityTypeName: role.EntityTypeName,
		FieldEntityRegion:   role.EntityRegion,
	}

	var dependencies []string
	if teamChangeID != "" {
		dependencies = append(dependencies, teamChangeID)
	}

	portalChangeID := findChangeID(plan, ResourceTypePortal, portalRef)
	if portalChangeID != "" {
		dependencies = append(dependencies, portalChangeID)
	}

	if tags.IsRefPlaceholder(role.EntityID) {
		dependencies = appendRoleEntityDependency(dependencies, plan, role.EntityID, role.EntityTypeName)
	}

	refs := map[string]ReferenceInfo{
		FieldPortalID: {
			Ref: portalRef,
			LookupFields: map[string]string{
				FieldName: portalName,
			},
		},
		FieldTeamID: {
			Ref: teamRef,
			LookupFields: map[string]string{
				FieldName: teamName,
			},
		},
	}

	if portalID != "" {
		refs[FieldPortalID] = ReferenceInfo{
			Ref: portalRef,
			ID:  portalID,
		}
	}

	if teamID != "" {
		refs[FieldTeamID] = ReferenceInfo{
			Ref: teamRef,
			ID:  teamID,
			LookupFields: map[string]string{
				FieldName: teamName,
			},
		}
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionCreate, ResourceTypePortalTeamRole, role.GetRef()),
		ResourceType: ResourceTypePortalTeamRole,
		ResourceRef:  role.GetRef(),
		Action:       ActionCreate,
		Fields:       fields,
		DependsOn:    dependencies,
		Namespace:    parentNamespace,
		References:   refs,
	}

	plan.AddChange(change)

	if p.logger != nil {
		p.logger.Debug("Queued portal team role create change",
			slog.String("change_id", change.ID),
			slog.String("team_ref", teamRef),
			slog.String("portal_ref", portalRef),
			slog.Any("fields", fields))
	}
}

func (p *Planner) planPortalTeamRoleDelete(
	parentNamespace string,
	portalRef string,
	portalName string,
	portalID string,
	teamRef string,
	teamName string,
	teamID string,
	role state.PortalTeamRole,
	plan *Plan,
) {
	refs := map[string]ReferenceInfo{
		FieldPortalID: {
			Ref: portalRef,
			ID:  portalID,
			LookupFields: map[string]string{
				FieldName: portalName,
			},
		},
		FieldTeamID: {
			Ref: teamRef,
			ID:  teamID,
			LookupFields: map[string]string{
				FieldName: teamName,
			},
		},
	}

	change := PlannedChange{
		ID:           p.nextChangeID(ActionDelete, ResourceTypePortalTeamRole, role.RoleName),
		ResourceType: ResourceTypePortalTeamRole,
		ResourceRef:  role.RoleName,
		ResourceID:   role.ID,
		Action:       ActionDelete,
		Fields: map[string]any{
			FieldRoleName:       role.RoleName,
			FieldEntityID:       role.EntityID,
			FieldEntityTypeName: role.EntityTypeName,
			FieldEntityRegion:   role.EntityRegion,
		},
		DependsOn:  []string{},
		Namespace:  parentNamespace,
		References: refs,
		Parent: &ParentInfo{
			Ref: teamRef,
			ID:  teamID,
		},
	}

	plan.AddChange(change)

	if p.logger != nil {
		p.logger.Debug("Queued portal team role delete change",
			slog.String("change_id", change.ID),
			slog.String("team_ref", teamRef),
			slog.String("portal_ref", portalRef),
			slog.Any("fields", change.Fields))
	}
}

func buildPortalTeamRoleKey(roleName, entityID, entityTypeName, entityRegion string) string {
	return fmt.Sprintf("%s|%s|%s|%s", roleName, entityID, entityTypeName, strings.ToLower(entityRegion))
}

func findChangeID(plan *Plan, resourceType string, resourceRef string) string {
	for _, change := range plan.Changes {
		if change.ResourceType == resourceType && change.ResourceRef == resourceRef {
			return change.ID
		}
	}
	return ""
}
