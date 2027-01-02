//go:build e2e

package harness

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/state"
)

const cloudGatewayResetEndpoint = "cloud-gateways/configurations"

func hostedResetControlPlanes(inventory []*resetResource) map[string]struct{} {
	parents := make(map[string]struct{})
	for _, r := range inventory {
		if r.listErr != nil || (r.spec.Endpoint != "control-planes" && r.spec.Endpoint != "ai-gateways") {
			continue
		}
		for _, item := range r.items {
			id, _ := item["id"].(string)
			if id == "" || !shouldDeleteResource(item) {
				continue
			}
			if r.spec.Endpoint == "ai-gateways" {
				mode, _ := item["deployment_type"].(string)
				if mode != "managed" && mode != "serverless" {
					continue
				}
			} else {
				config, _ := item["config"].(map[string]any)
				hosted, _ := config["cloud_gateway"].(bool)
				clusterType, _ := config["cluster_type"].(string)
				if !hosted && clusterType != "CLUSTER_TYPE_SERVERLESS" && clusterType != "CLUSTER_TYPE_SERVERLESS_V1" {
					continue
				}
			}
			parents[id] = struct{}{}
		}
	}
	return parents
}

func resetCloudGatewayConfigurations(
	ctx context.Context, globalURL, token string, parents map[string]struct{},
	policy HTTPRetryPolicy, transportOptions HTTPTransportOptions,
) (result resetEndpoint, resetErr error) {
	endpoint := strings.TrimRight(globalURL, "/") + "/v2/" + cloudGatewayResetEndpoint
	session := newResetHTTPSession(policy.RequestTimeout, transportOptions)
	defer session.Close()
	started := time.Now()
	total, deleted := 0, 0
	defer func() {
		session.metrics.Duration = time.Since(started)
		result = resetEndpointResult("v2", cloudGatewayResetEndpoint, total, deleted, session.Metrics(), resetErr)
	}()

	rows, err := retryListAllItems(ctx, session, endpoint, token, cloudGatewayResetEndpoint, policy)
	if err != nil {
		return result, err
	}
	var selected []components.ConfigurationManifest
	for _, row := range rows {
		id, _ := row["control_plane_id"].(string)
		if _, ok := parents[id]; !ok {
			continue
		}
		data, err := json.Marshal(row)
		if err != nil {
			return result, err
		}
		var config components.ConfigurationManifest
		if err := json.Unmarshal(data, &config); err != nil {
			return result, fmt.Errorf("decode Cloud Gateway configuration: %w", err)
		}
		selected = append(selected, config)
	}
	current, err := state.CurrentCloudGatewayConfigurations(selected)
	if err != nil {
		return result, err
	}
	total = len(current)
	keys := slices.SortedFunc(maps.Keys(current), func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	for _, key := range keys {
		config := current[key]
		if !state.CloudGatewayConfigurationActive(config) {
			continue
		}
		if err := deprovisionResetCloudGateway(ctx, session, endpoint, token, config); err != nil {
			return result, fmt.Errorf("deprovision Cloud Gateway configuration %q: %w", config.ID, err)
		}
		deleted++
	}
	return result, nil
}

func deprovisionResetCloudGateway(
	ctx context.Context, session *resetHTTPSession, endpoint, token string, config components.ConfigurationManifest,
) error {
	if config.Kind == nil || config.Type == nil {
		return fmt.Errorf("missing configuration kind or type")
	}
	if len(config.DataplaneGroupConfig) > 0 {
		request := components.CreateConfigurationRequest{
			ControlPlaneID: config.ControlPlaneID, ControlPlaneGeo: config.ControlPlaneGeo,
			Kind: config.Kind, Type: config.Type, ManagedBy: config.ManagedBy,
			DataplaneGroups: []components.CreateConfigurationDataPlaneGroup{},
		}
		if *config.Kind == components.ConfigurationKindDedicatedV0 {
			request.Version = config.Version
			request.APIAccess = config.APIAccess
		}
		payload, err := json.Marshal(request)
		if err != nil {
			return err
		}
		parentID, geo := config.ControlPlaneID, config.ControlPlaneGeo
		started := time.Now()
		config, err = resetCloudGatewayRequest(ctx, session.Client(), http.MethodPut, endpoint, token, payload)
		session.RecordDelete(time.Since(started))
		session.recordEvent("delete", 1, time.Since(started), err)
		if err != nil {
			return err
		}
		if config.ID == "" || config.ControlPlaneID != parentID || config.ControlPlaneGeo != geo ||
			len(config.DataplaneGroupConfig) != 0 {
			return fmt.Errorf("expected an empty Cloud Gateway configuration in the Konnect response")
		}
	}

	detailURL := endpoint + "/" + url.PathEscape(config.ID)
	// Use the reset deadline and a limit even when the caller has disabled that deadline.
	for range 90 {
		if !state.CloudGatewayConfigurationActive(config) {
			return nil
		}
		if err := sleepWithContext(ctx, 2*time.Second); err != nil {
			return err
		}
		started := time.Now()
		observed, err := resetCloudGatewayRequest(ctx, session.Client(), http.MethodGet, detailURL, token, nil)
		session.RecordList(time.Since(started))
		if err != nil {
			return err
		}
		if observed.ID != config.ID || len(observed.DataplaneGroupConfig) != 0 {
			return fmt.Errorf("unexpected Cloud Gateway configuration change while waiting for deprovisioning")
		}
		config = observed
	}
	return fmt.Errorf("timed out waiting for data plane groups to terminate")
}

func resetCloudGatewayRequest(
	ctx context.Context, client *http.Client, method, endpoint, token string, body []byte,
) (components.ConfigurationManifest, error) {
	var config components.ConfigurationManifest
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return config, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return config, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return config, &httpError{
			status: resp.StatusCode,
			body:   strings.TrimSpace(string(data)),
			header: resp.Header.Clone(),
		}
	}
	err = json.NewDecoder(resp.Body).Decode(&config)
	return config, err
}
