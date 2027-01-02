package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/validator"
	"github.com/kong/kongctl/internal/util"
)

type meshControlPlaneExecutor struct {
	api    *state.MeshControlPlaneAPI
	dryRun bool
}

func (e meshControlPlaneExecutor) ResourceType() string { return planner.ResourceTypeMeshControlPlane }

func (e meshControlPlaneExecutor) ValidatePayload(_ context.Context, change planner.PlannedChange) error {
	nameField := planner.FieldName
	if change.Action != planner.ActionCreate {
		nameField = planner.FieldExpectedSelector
	}
	name, _ := change.Fields[nameField].(string)
	if err := resources.ValidateMeshControlPlaneName(name); err != nil {
		return err
	}
	if err := validator.NewNamespaceValidator().ValidateNamespace(change.Namespace); err != nil {
		return err
	}
	if change.Action != planner.ActionCreate {
		timestamp, _ := change.Fields[planner.FieldMeshExpectedUpdatedAt].(string)
		if !util.IsValidUUID(change.ResourceID) || timestamp == "" {
			return fmt.Errorf(
				"mesh control plane change requires a valid ID and observed update timestamp; regenerate the plan",
			)
		}
	}
	for key, value := range change.Fields {
		switch key {
		case planner.FieldName:
			text, ok := value.(string)
			if !ok || change.Action == planner.ActionDelete {
				return fmt.Errorf("invalid Mesh control plane name")
			}
			if err := resources.ValidateMeshControlPlaneName(text); err != nil {
				return err
			}
		case planner.FieldExpectedSelector:
			if change.Action == planner.ActionCreate {
				return fmt.Errorf("unexpected Mesh creation selector")
			}
		case planner.FieldMeshExpectedUpdatedAt:
			if change.Action == planner.ActionCreate {
				return fmt.Errorf("unexpected Mesh control plane creation field %q", key)
			}
		case planner.FieldVersion:
			version, ok := value.(string)
			if change.Action != planner.ActionCreate || !ok || !resources.IsMeshControlPlaneVersion(version) {
				return fmt.Errorf("mesh control plane version is supported only on create and must be v2 or v3")
			}
		case planner.FieldMeshFeatures:
			if change.Action != planner.ActionCreate {
				return fmt.Errorf("mesh control plane features are create-only")
			}
			if _, err := meshFeatures(value); err != nil {
				return err
			}
		case planner.FieldDescription:
			description, ok := value.(string)
			if !ok || change.Action == planner.ActionDelete {
				return fmt.Errorf("invalid Mesh control plane description")
			}
			if err := resources.ValidateMeshControlPlaneDescription(&description); err != nil {
				return err
			}
		case planner.FieldLabels:
			if change.Action == planner.ActionDelete {
				return fmt.Errorf("unexpected labels on Mesh control plane delete")
			}
			var values map[string]string
			switch raw := value.(type) {
			case map[string]string:
				values = raw
			case map[string]any:
				values = make(map[string]string, len(raw))
				for k, v := range raw {
					label, ok := v.(string)
					if !ok {
						return fmt.Errorf("mesh control plane label %q must be a string", k)
					}
					values[k] = label
				}
			default:
				return fmt.Errorf("invalid Mesh control plane labels")
			}
			for k := range values {
				if err := resources.ValidateMeshControlPlaneLabelKey(k); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("unsupported Mesh control plane field %q", key)
		}
	}
	switch change.Action {
	case planner.ActionCreate:
		if change.Fields[planner.FieldVersion] == nil {
			return fmt.Errorf("mesh control plane creation requires a version")
		}
		if _, ok := change.Protection.(bool); change.Protection != nil && !ok {
			return fmt.Errorf("invalid Mesh control plane creation protection")
		}
		if len(e.createRequest(&change).Labels) > 10 {
			return fmt.Errorf("mesh control plane label limit is 10 including kongctl labels")
		}
	case planner.ActionUpdate:
		old, next, valid := plannedProtectionTransition(change.Protection)
		if change.Protection != nil && (!valid || old == next) {
			return fmt.Errorf("invalid Mesh control plane protection transition")
		}
	case planner.ActionDelete:
		if change.Protection != nil || change.ForceDelete {
			return fmt.Errorf("mesh control plane deletes cannot override protection")
		}
	case planner.ActionExternalTool:
		return fmt.Errorf("mesh control planes do not support external-tool plan actions")
	default:
		return fmt.Errorf("unsupported Mesh control plane action %q", change.Action)
	}
	return nil
}

func meshDescription(fields map[string]any) *string {
	if description, exists := fields[planner.FieldDescription].(string); exists {
		return &description
	}
	return nil
}

func (e meshControlPlaneExecutor) createRequest(change *planner.PlannedChange) state.CreateMeshControlPlane {
	features, _ := meshFeatures(change.Fields[planner.FieldMeshFeatures])
	return state.CreateMeshControlPlane{
		Features: features,
		Name:     change.Fields[planner.FieldName].(string), Version: change.Fields[planner.FieldVersion].(string),
		Description: meshDescription(change.Fields),
		Labels: labels.BuildCreateLabels(
			labels.ExtractLabelsFromField(change.Fields[planner.FieldLabels]),
			change.Namespace,
			change.Protection,
		),
	}
}

func (e meshControlPlaneExecutor) create(ctx context.Context, change *planner.PlannedChange) (string, error) {
	if e.dryRun {
		return "", nil
	}
	request := e.createRequest(change)
	planes, err := e.api.List(ctx)
	if err != nil {
		return "", err
	}
	for _, plane := range planes {
		if plane.Name == request.Name {
			return "", fmt.Errorf("mesh control plane %q now exists; regenerate the plan", request.Name)
		}
	}
	return e.api.Create(ctx, request)
}

func (e meshControlPlaneExecutor) fresh(
	ctx context.Context,
	change *planner.PlannedChange,
) (*state.MeshControlPlane, error) {
	current, err := e.api.Get(ctx, change.ResourceID)
	if err != nil || current == nil {
		return current, err
	}
	if !current.OwnedBy(change.Namespace) || current.Name != change.Fields[planner.FieldExpectedSelector] ||
		current.UpdatedAt != change.Fields[planner.FieldMeshExpectedUpdatedAt] {
		return nil, fmt.Errorf(
			"mesh control plane %s changed since planning; check its ownership and regenerate the plan",
			current.ID,
		)
	}
	return current, nil
}

func (e meshControlPlaneExecutor) update(ctx context.Context, change *planner.PlannedChange) (string, error) {
	if e.dryRun {
		return change.ResourceID, nil
	}
	current, err := e.fresh(ctx, change)
	if err != nil {
		return "", err
	}
	if current == nil {
		return "", fmt.Errorf("mesh control plane %s no longer exists", change.ResourceID)
	}
	old, _, transition := plannedProtectionTransition(change.Protection)
	protected := labels.IsProtectedResource(current.Labels)
	if (transition && old != protected) || (!transition && protected) {
		return "", fmt.Errorf("mesh control plane %s is protected or its protection has changed", current.ID)
	}
	if protected && (change.Fields[planner.FieldDescription] != nil ||
		change.Fields[planner.FieldLabels] != nil || change.Fields[planner.FieldName] != nil) {
		return "", fmt.Errorf(
			"mesh control plane %s is protected; clear protection before updating other fields",
			current.ID,
		)
	}
	expected := meshTargetLabels(current.Labels, change.Fields, change.Protection)
	if len(expected) > 10 {
		return "", fmt.Errorf("mesh control plane label limit is 10 including kongctl labels")
	}
	request := state.PatchMeshControlPlane{Description: meshDescription(change.Fields)}
	if name, rename := change.Fields[planner.FieldName].(string); rename && name != current.Name {
		inventory, err := e.api.List(ctx)
		if err != nil {
			return "", err
		}
		for _, plane := range inventory {
			if plane.Name == name && plane.ID != current.ID {
				return "", fmt.Errorf("mesh control plane name %q is already taken; regenerate the plan", name)
			}
		}
		request.Name = &name
	}
	if !maps.Equal(expected, current.Labels) {
		request.Labels = state.MeshLabelPatch(current.Labels, expected)
		if len(request.Labels) > 10 {
			return "", fmt.Errorf(
				"mesh label patch exceeds the API limit of 10 entries; remove old labels in a separate apply first",
			)
		}
	}
	if request.Name == nil && request.Description == nil && len(request.Labels) == 0 {
		return current.ID, nil
	}
	return current.ID, e.api.Patch(ctx, current.ID, request, expected)
}

func (e meshControlPlaneExecutor) remove(ctx context.Context, change *planner.PlannedChange) error {
	if e.dryRun {
		return nil
	}
	current, err := e.fresh(ctx, change)
	if err != nil || current == nil {
		return err
	}
	if labels.IsProtectedResource(current.Labels) {
		return fmt.Errorf("mesh control plane %s is protected", current.ID)
	}
	if err := e.api.VerifyNoZones(ctx, *current); err != nil {
		return err
	}
	return e.api.Delete(ctx, current.ID)
}

func (e *Executor) registerMeshControlPlaneExecutor() {
	mesh := meshControlPlaneExecutor{api: e.client.MeshControlPlaneAPI(), dryRun: e.dryRun}
	e.registerResourceExecutor(resourceExecutor{
		contract: mesh, create: mesh.create, update: mesh.update, remove: mesh.remove,
	})
}

func meshFeatures(value any) ([]resources.MeshControlPlaneFeature, error) {
	if value == nil {
		return nil, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var features []resources.MeshControlPlaneFeature
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&features); err != nil {
		return nil, err
	}
	return features, resources.ValidateMeshControlPlaneFeatures(features)
}

func meshTargetLabels(current map[string]string, fields map[string]any, protection any) map[string]string {
	_, next, transition := plannedProtectionTransition(protection)
	expected := make(map[string]string)
	maps.Copy(expected, current)
	desired, labelsChanged := fields[planner.FieldLabels]
	if labelsChanged {
		maps.DeleteFunc(expected, func(k, _ string) bool { return !labels.IsKongctlLabel(k) })
		maps.Copy(expected, labels.ExtractLabelsFromField(desired))
	}
	if transition {
		if next {
			expected[labels.ProtectedKey] = labels.TrueValue
		} else {
			delete(expected, labels.ProtectedKey)
		}
	}
	return expected
}
