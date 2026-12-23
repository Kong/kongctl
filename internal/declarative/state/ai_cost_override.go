package state

import (
	"context"
	"net/http"

	c "github.com/Kong/sdk-konnect-go/models/components"
	o "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/Kong/sdk-konnect-go/retry"
	declerrors "github.com/kong/kongctl/internal/declarative/errors"
	"github.com/kong/kongctl/internal/konnect/httpclient"
)

func (a *AICostAPI) GetBudgetOverride(ctx context.Context, budgetID, overrideID string) (AICostObject, error) {
	response, err := a.sdk.Budgets.GetCostBudgetOverride(ctx, budgetID, overrideID)
	if declerrors.ExtractStatusCodeFromError(err) == http.StatusNotFound {
		return nil, nil
	}
	return costResult(response.GetAICostBudgetOverride(), err)
}

// PatchBudgetOverrideOwnership sends only the audit reason and ownership keys.
func (a *AICostAPI) PatchBudgetOverrideOwnership(
	ctx context.Context, budgetID, overrideID, reason string, metadata map[string]*string,
) (AICostObject, error) {
	response, err := a.sdk.Budgets.UpdateCostBudgetOverride(httpclient.WithoutRetries(ctx),
		o.UpdateCostBudgetOverrideRequest{
			BudgetID: budgetID, OverrideID: overrideID,
			AICostBudgetOverridePatch: c.AICostBudgetOverridePatch{Reason: reason, ManagedBy: metadata},
		}, o.WithRetries(retry.Config{Strategy: httpclient.RetryStrategyNone}))
	return costResult(response.GetAICostBudgetOverride(), err)
}

func (v AICostObject) IsLiveBudgetOverride() bool {
	return v["state"] == "active" || v["state"] == "scheduled"
}

func ValidateBudgetOverrideRequest(fields map[string]any, create bool) error {
	if create {
		_, err := costRequest[o.CreateCostBudgetOverrideRequestBody](fields)
		return err
	}
	_, err := costRequest[o.UpsertCostBudgetOverrideRequestBody](fields)
	return err
}

func (a *AICostAPI) WriteBudgetOverride(
	ctx context.Context, budgetID, overrideID string, fields map[string]any,
) (AICostObject, error) {
	ctx = httpclient.WithoutRetries(ctx)
	noRetries := o.WithRetries(retry.Config{Strategy: httpclient.RetryStrategyNone})
	if overrideID == "" {
		request, err := costRequest[o.CreateCostBudgetOverrideRequestBody](fields)
		if err != nil {
			return nil, err
		}
		response, err := a.sdk.Budgets.CreateCostBudgetOverride(ctx, budgetID, request, noRetries)
		return costResult(response.GetAICostBudgetOverride(), err)
	}
	request, err := costRequest[o.UpsertCostBudgetOverrideRequestBody](fields)
	if err != nil {
		return nil, err
	}
	response, err := a.sdk.Budgets.UpsertCostBudgetOverride(ctx, o.UpsertCostBudgetOverrideRequest{
		BudgetID: budgetID, OverrideID: overrideID, RequestBody: request,
	}, noRetries)
	return costResult(response.GetAICostBudgetOverride(), err)
}

func (a *AICostAPI) EndBudgetOverride(ctx context.Context, budgetID, overrideID, reason string) error {
	_, err := a.sdk.Budgets.EndCostBudgetOverride(httpclient.WithoutRetries(ctx), o.EndCostBudgetOverrideRequest{
		BudgetID: budgetID, OverrideID: overrideID,
		AICostBudgetOverrideEndInput: c.AICostBudgetOverrideEndInput{Reason: reason},
	}, o.WithRetries(retry.Config{Strategy: httpclient.RetryStrategyNone}))
	return err
}
