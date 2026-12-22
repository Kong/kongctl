package state

import (
	"context"

	c "github.com/Kong/sdk-konnect-go/models/components"
	o "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/Kong/sdk-konnect-go/retry"
	"github.com/kong/kongctl/internal/konnect/httpclient"
)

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
