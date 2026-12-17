package executor

// registerAIGatewayExecutors is the runtime inventory for AI Gateway resources.
// Each entry supplies construction, supported actions, and payload validation.
func (e *Executor) registerAIGatewayExecutors() {
	client, dryRun := e.client, e.dryRun
	e.registerResourceExecutor(e.managedLabelResource(NewAIGatewayAdapter(client)))

	registerChild := func(resource resourceExecutor) {
		e.registerResourceExecutor(prepareResourceExecutor(resource, e.syncResolvedAIGatewayID))
	}
	registerChild(e.aiGatewaySettingsExecutor())
	registerChild(e.crudResource(NewAIGatewayProviderAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayAuthStrategyAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayCustomPolicyAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayPolicyAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayAgentAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayConsumerAdapter(client)))
	credentialAdapter := NewAIGatewayConsumerCredentialAdapter(client)
	credentialAdapter.initiallyProtectedConsumer = func(id string) bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.initiallyProtectedConsumers[id]
	}
	registerChild(createDeleteResourceExecutor(
		NewBaseCreateDeleteExecutor(credentialAdapter, dryRun),
	))

	consumerGroup := e.crudResource(NewAIGatewayConsumerGroupAdapter(client))
	consumerGroup.create = afterResourceWrite(consumerGroup.create, e.syncAIGatewayConsumerGroupConsumers)
	consumerGroup.update = afterResourceWrite(consumerGroup.update, e.syncAIGatewayConsumerGroupConsumers)
	registerChild(consumerGroup)

	registerChild(e.crudResource(NewAIGatewayModelAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayMCPServerAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayDatastoreAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayVaultAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayConfigStoreAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayConfigStoreSecretAdapter(client)))
	registerChild(createDeleteResourceExecutor(
		NewBaseCreateDeleteExecutor(NewAIGatewayDataPlaneCertificateAdapter(client), dryRun),
	))
	registerChild(e.crudResource(NewAIGatewayCertificateAdapter(client)))
	registerChild(e.crudResource(NewAIGatewayCACertificateAdapter(client)))
	registerChild(e.crudResource(NewAIGatewaySNIAdapter(client)))
}
