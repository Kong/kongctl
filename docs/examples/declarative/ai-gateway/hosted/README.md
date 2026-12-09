# Hosted AI Gateway

These manifests declare an AI Gateway, an OpenAI provider and model, and a
hosted Cloud Gateway configuration. Choose one runtime for your deployment.

- [Dedicated](dedicated.yaml) uses a managed AI Gateway and an existing Cloud
  Gateway network. Set `CLOUD_GATEWAY_NETWORK_NAME` and adjust the cloud
  provider and region to match the network.
- [Serverless](serverless.yaml) uses a serverless AI Gateway. Choose a
  supported serverless placement for your organization.

Set `OPENAI_API_KEY` in the environment. Set `control_plane_geo` to the geo
of your AI Gateway control plane, independently of the data plane region.

Review the plan, then apply the selected file:

```sh
kongctl plan --mode apply -f dedicated.yaml
kongctl apply -f dedicated.yaml
```

Use the proxy hostname reported when provisioning completes. For the public
examples, set `PROXY_URL` to the HTTPS URL for that hostname and send a request:

```sh
curl --fail-with-body "${PROXY_URL}/v1/chat/completions" \
  -H 'Content-Type: application/json' \
  -d '{"model":"my-gpt-4o","messages":[{"role":"user","content":"Say hello"}]}'
```

Use `kongctl get cloud-gateways` to list the current deployments visible to
your profile and `kongctl get cloud-gateway <configuration-id> -o json` to
inspect one configuration, including group state and proxy hostnames.
`kongctl list cloud-gateways` also lists the deployments.

Reapplying the same file leaves the runtime unchanged. Set
`dataplane_groups: []` and apply to deprovision the runtime while retaining
the AI Gateway. The existing network remains available for other deployments.

To find a Dedicated network, run `kongctl get cloud-gateways networks` or
`kongctl get networks`. Pass a network UUID for details, or use `-o json`
to retrieve full IDs and placement information.

For a reusable network reference, declare it in a root collection and use
`cloud_gateway_network_id: !ref shared-network#id` in each relevant group:

```yaml
cloud_gateway_networks:
  - ref: shared-network
    _external:
      selector:
        matchFields:
          name: shared-ai-network
          region: eu-west-1
```

Use `_external.id` when the network ID is already known. The ID field in a
group also accepts a literal ID or `!env`.

To verify both examples in a test organization, set
`KONGCTL_HOSTED_AI_TEST_PROFILE` to its kongctl profile and run this from the
repository root. The test provisions both runtimes, makes upstream model
requests, checks reapply, and removes the test gateways.

```sh
make build
go test -tags=integration -run '^TestHostedAIGatewayLive$' -timeout 90m \
  ./test/integration/declarative
```
