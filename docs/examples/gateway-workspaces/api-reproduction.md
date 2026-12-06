# API Implementation rejects a named-workspace service

Observed against `https://us.api.konghq.com` on December 6, 2026.
These use the existing generic `kongctl api` HTTP client; no declarative
planning, resource lookup, Konnect SDK, or decK is involved. The same methods,
paths, and JSON bodies can be sent using curl or any other HTTP client.

Use an authenticated profile for a disposable test organization. Replace the
example IDs with each response's `id`. Response excerpts omit unrelated
fields.

1. Create a hybrid control plane:

   ```sh
   kongctl api post /v2/control-planes \
     name=workspace-implementation-repro \
     cluster_type=CLUSTER_TYPE_CONTROL_PLANE -o json
   ```

   Response: **201**, `{"id":"<cp-id>"}`. Save that ID:

   ```sh
   CP_ID='paste-control-plane-id'
   ```

2. Create the named workspace:

   ```sh
   kongctl api post \
     "/v2/control-planes/$CP_ID/core-entities/workspaces" \
     name=finance -o json
   ```

   Response: **201**, `{"id":"<workspace-id>","name":"finance"}`.

3. Create a service in that workspace:

   ```sh
   kongctl api post \
     "/v2/control-planes/$CP_ID/core-entities/finance/services" \
     name=payments host=finance.example.com protocol=https port:=443 -o json
   ```

   Response: **201**:

   ```json
   {"id":"<service-id>","name":"payments","host":"finance.example.com"}
   ```

   ```sh
   SERVICE_ID='paste-service-id'
   ```

4. Create an API:

   ```sh
   kongctl api post /v3/apis name=workspace-implementation-repro -o json
   ```

   Response: **201**, `{"id":"<api-id>"}`.

   ```sh
   API_ID='paste-api-id'
   ```

5. Confirm the service exists in `finance` immediately before linking it:

   ```sh
   kongctl api get \
     "/v2/control-planes/$CP_ID/core-entities/finance/services/$SERVICE_ID" \
     -o json
   ```

   Response: **200**, with exactly the service ID and host from step 3.

6. Create the API Implementation using that same service UUID:

   ```sh
   kongctl api post "/v3/apis/$API_ID/implementations" \
     "service:={\"control_plane_id\":\"$CP_ID\",\"id\":\"$SERVICE_ID\"}" \
     -o json
   ```

   Actual response: **400**:

   ```json
   {
     "status": 400,
     "title": "Bad Request",
     "detail": "This control plane service does not exist",
     "invalid_parameters": [{
       "field": "control_plane_id",
       "rule": "missing_reference",
       "reason": "This control plane service does not exist",
       "source": "body"
     }]
   }
   ```

   Expected: **201**, associating the existing service. A later repeat of
   steps 5 and 6 also returned 200 then 400.

For the comparison, create another `payments` service using the step 3
command with `default/services` and `host=default.example.com`. Repeat step 6
with that new UUID and the same control-plane/API IDs. This returned **201**,
and fetching the resulting implementation by ID returned **200**.

The failing request can also be sent directly with curl:

```sh
curl -i -X POST \
  "https://us.api.konghq.com/v3/apis/$API_ID/implementations" \
  -H "Authorization: Bearer $KONNECT_TOKEN" \
  -H 'Content-Type: application/json' \
  -d "{\"service\":{\"control_plane_id\":\"$CP_ID\",\"id\":\"$SERVICE_ID\"}}"
```

After inspection, remove only the resources created for this reproduction:

```sh
kongctl api delete "/v3/apis/$API_ID"
kongctl api delete "/v2/control-planes/$CP_ID"
```
