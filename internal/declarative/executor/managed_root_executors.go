package executor

func (e *Executor) registerAuthStrategyExecutor() {
	e.registerResourceExecutor(
		prepareResourceWrites(e.managedLabelResource(NewAuthStrategyAdapter(e.client)), e.syncResolvedDCRProviderID),
	)
}

func (e *Executor) registerDCRProviderExecutor() {
	e.registerResourceExecutor(e.managedLabelResource(NewDCRProviderAdapter(e.client)))
}

func (e *Executor) registerCatalogServiceExecutor() {
	e.registerResourceExecutor(e.managedLabelResource(NewCatalogServiceAdapter(e.client)))
}

func (e *Executor) registerDashboardExecutor() {
	e.registerResourceExecutor(e.managedLabelResource(NewDashboardAdapter(e.client)))
}
