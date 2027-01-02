package planner

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

func normalizeAIGatewayPayloadsForComparison(
	currentPayload map[string]any,
	desiredPayload map[string]any,
) (map[string]any, map[string]any) {
	currentCompare := normalizeAIGatewayJSONMap(currentPayload)
	desiredCompare := normalizeAIGatewayJSONMap(desiredPayload)

	pruneNilValues(currentCompare)
	pruneNilValues(desiredCompare)
	normalizeAIGatewayUnorderedCollections(currentCompare)
	normalizeAIGatewayUnorderedCollections(desiredCompare)
	pruneAIGatewayDefaultsMissingFromPeer(currentCompare, desiredCompare)
	pruneAIGatewayDefaultsMissingFromPeer(desiredCompare, currentCompare)
	pruneEmptyContainersMissingFromPeer(currentCompare, desiredCompare)
	pruneEmptyContainersMissingFromPeer(desiredCompare, currentCompare)

	return currentCompare, desiredCompare
}

func normalizeAIGatewayVaultPayloadsForComparison(
	currentPayload map[string]any,
	desiredPayload map[string]any,
) (map[string]any, map[string]any) {
	currentCompare, desiredCompare := normalizeAIGatewayPayloadsForComparison(currentPayload, desiredPayload)
	pruneAIGatewayVaultDefaultsMissingFromPeer(currentCompare, desiredCompare)
	pruneAIGatewayVaultDefaultsMissingFromPeer(desiredCompare, currentCompare)
	pruneEmptyContainersMissingFromPeer(currentCompare, desiredCompare)
	pruneEmptyContainersMissingFromPeer(desiredCompare, currentCompare)
	return currentCompare, desiredCompare
}

func pruneAIGatewayVaultDefaultsMissingFromPeer(payload, peer map[string]any) {
	config, ok := payload[FieldConfig].(map[string]any)
	if !ok {
		return
	}
	peerConfig, _ := peer[FieldConfig].(map[string]any)
	// These API defaults have no default tags in the SDK. Keep them scoped to
	// vault config so similarly named fields on other resources retain drift.
	switch payload[FieldType] {
	case "aws", "gcp", "azure", "conjur", "hcv", "env":
		if _, exists := peerConfig["base64_decode"]; !exists && boolValueEqual(config["base64_decode"], false) {
			delete(config, "base64_decode")
		}
	}
	var emptyStringDefaults []string
	switch payload[FieldType] {
	case "aws":
		emptyStringDefaults = []string{"assume_role_arn", "endpoint_url", "sts_endpoint_url"}
	case "hcv":
		emptyStringDefaults = []string{"namespace"}
		if config["auth_method"] == "aws_iam" {
			emptyStringDefaults = append(
				emptyStringDefaults,
				"assume_role_arn",
				"sts_endpoint_url",
				"role_session_name",
			)
		}
	}
	for _, key := range emptyStringDefaults {
		if _, exists := peerConfig[key]; !exists && stringValueEqual(config[key], "") {
			delete(config, key)
		}
	}
}

func normalizeAIGatewayPolicyPayloadsForComparison(
	currentPayload map[string]any,
	desiredPayload map[string]any,
) (map[string]any, map[string]any) {
	currentPolicyPayload := normalizeAIGatewayJSONMap(currentPayload)
	desiredPolicyPayload := normalizeAIGatewayJSONMap(desiredPayload)
	currentCompare, desiredCompare := normalizeAIGatewayPayloadsForComparison(currentPayload, desiredPayload)

	projectAIGatewayPolicyConfigForComparison(
		currentCompare,
		desiredCompare,
		currentPolicyPayload,
		desiredPolicyPayload,
	)
	pruneEmptyContainersMissingFromPeer(currentCompare, desiredCompare)
	pruneEmptyContainersMissingFromPeer(desiredCompare, currentCompare)

	return currentCompare, desiredCompare
}

func diffAIGatewayPayloads(
	currentPayload map[string]any,
	desiredPayload map[string]any,
	currentCompare map[string]any,
	desiredCompare map[string]any,
) map[string]FieldChange {
	changedFields := make(map[string]FieldChange)
	keys := make(map[string]struct{})
	for key := range currentCompare {
		keys[key] = struct{}{}
	}
	for key := range desiredCompare {
		keys[key] = struct{}{}
	}
	for key := range keys {
		equal := reflect.DeepEqual(currentCompare[key], desiredCompare[key])
		if key == FieldManagedBy {
			equal = managedByValuesEqual(currentCompare[key], desiredCompare[key])
		}
		if !equal {
			changedFields[key] = FieldChange{Old: currentPayload[key], New: desiredPayload[key]}
		}
	}
	return changedFields
}

func normalizeAIGatewayJSONMap(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return clonePayloadMap(payload)
	}
	var normalized map[string]any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return clonePayloadMap(payload)
	}
	return normalized
}

func scrubAIGatewayWriteOnlyFields(value any, isWriteOnly func(string) bool) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if isWriteOnly(key) {
				if references, ok := projectPublicVaultReferences(child); ok {
					result[key] = references
				}
				continue
			}
			result[key] = scrubAIGatewayWriteOnlyFields(child, isWriteOnly)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i := range typed {
			result[i] = scrubAIGatewayWriteOnlyFields(typed[i], isWriteOnly)
		}
		return result
	default:
		return value
	}
}

func scrubAIGatewayUpstreamWriteOnlyFields(value any) any {
	return scrubAIGatewayWriteOnlyFields(value, isAIGatewayUpstreamWriteOnlyField)
}

func isAIGatewayUpstreamWriteOnlyField(key string) bool {
	switch strings.ToLower(key) {
	case "secret_access_key", "session_token", "client_secret", "service_account_json":
		return true
	default:
		return false
	}
}

type aiGatewayPayloadPairNormalizer func(map[string]any, map[string]any) (map[string]any, map[string]any)

func comparableAIGatewayWriteOnlyPayloads(
	current map[string]any,
	desired map[string]any,
	normalize aiGatewayPayloadPairNormalizer,
	isWriteOnlyField func(string) bool,
) (map[string]any, map[string]any) {
	currentComparable, desiredComparable := normalize(current, desired)
	currentComparable = scrubAIGatewayWriteOnlyFields(currentComparable, isWriteOnlyField).(map[string]any)
	desiredComparable = scrubAIGatewayWriteOnlyFields(desiredComparable, isWriteOnlyField).(map[string]any)
	pruneUnpairedAIGatewayWriteOnlyReferences(currentComparable, desiredComparable, isWriteOnlyField)
	return currentComparable, desiredComparable
}

func pruneUnpairedAIGatewayWriteOnlyReferences(
	current any,
	desired any,
	isWriteOnlyField func(string) bool,
) {
	switch currentTyped := current.(type) {
	case map[string]any:
		desiredTyped, ok := desired.(map[string]any)
		if !ok {
			return
		}
		for key, currentValue := range currentTyped {
			desiredValue, desiredHasKey := desiredTyped[key]
			if isWriteOnlyField(key) {
				if !desiredHasKey {
					delete(currentTyped, key)
				}
				continue
			}
			if desiredHasKey {
				pruneUnpairedAIGatewayWriteOnlyReferences(currentValue, desiredValue, isWriteOnlyField)
			}
		}
		for key := range desiredTyped {
			if isWriteOnlyField(key) {
				if _, currentHasKey := currentTyped[key]; !currentHasKey {
					delete(desiredTyped, key)
				}
			}
		}
	case []any:
		desiredTyped, ok := desired.([]any)
		if !ok {
			return
		}
		for i := range min(len(currentTyped), len(desiredTyped)) {
			pruneUnpairedAIGatewayWriteOnlyReferences(currentTyped[i], desiredTyped[i], isWriteOnlyField)
		}
	}
}

func pruneNilValues(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if child == nil {
				delete(typed, key)
				continue
			}
			typed[key] = pruneNilValues(child)
		}
		return typed
	case []any:
		for i, child := range typed {
			typed[i] = pruneNilValues(child)
		}
		return typed
	default:
		return value
	}
}

func normalizeAIGatewayUnorderedCollections(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = normalizeAIGatewayUnorderedCollectionValue(key, child)
		}
		return typed
	case []any:
		for i, child := range typed {
			typed[i] = normalizeAIGatewayUnorderedCollections(child)
		}
		return typed
	default:
		return value
	}
}

func normalizeAIGatewayUnorderedCollectionValue(key string, value any) any {
	normalized := normalizeAIGatewayUnorderedCollections(value)
	switch key {
	case FieldTargets:
		return sortAIGatewayObjectSlice(normalized, FieldName, FieldProvider, FieldType, FieldAddress)
	case FieldFormats:
		return sortAIGatewayObjectSlice(normalized, FieldType)
	case "capabilities", "failover_criteria", "protocols":
		return sortAIGatewayStringSlice(normalized)
	default:
		return normalized
	}
}

func sortAIGatewayObjectSlice(value any, keys ...string) any {
	items, ok := value.([]any)
	if !ok {
		return value
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return value
		}
	}
	slices.SortStableFunc(items, func(a, b any) int {
		return strings.Compare(aiGatewayObjectSortKey(a, keys), aiGatewayObjectSortKey(b, keys))
	})
	return items
}

func aiGatewayObjectSortKey(value any, keys []string) string {
	payload, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if part, ok := aiGatewayScalarSortValue(payload[key]); ok {
			parts = append(parts, key+"="+part)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\x00")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(data)
}

func aiGatewayScalarSortValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case bool:
		if typed {
			return "true", true
		}
		return "false", true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case nil:
		return "", false
	default:
		data, err := json.Marshal(typed)
		if err != nil {
			return "", false
		}
		return string(data), true
	}
}

func sortAIGatewayStringSlice(value any) any {
	items, ok := stringSliceFromValue(value)
	if !ok {
		return value
	}
	slices.Sort(items)
	normalized := make([]any, len(items))
	for i, item := range items {
		normalized[i] = item
	}
	return normalized
}

func pruneAIGatewayDefaultsMissingFromPeer(payload map[string]any, peer map[string]any) {
	for key, value := range payload {
		var peerValue any
		if peer != nil {
			peerValue = peer[key]
		}

		if payloadMap, ok := value.(map[string]any); ok {
			var peerMap map[string]any
			if typed, ok := peerValue.(map[string]any); ok {
				peerMap = typed
			}
			pruneAIGatewayDefaultsMissingFromPeer(payloadMap, peerMap)
		}
		if payloadSlice, ok := value.([]any); ok {
			if peerSlice, ok := peerValue.([]any); ok {
				pruneAIGatewaySliceDefaultsMissingFromPeer(payloadSlice, peerSlice)
			}
		}

		if _, ok := peer[key]; !ok && isAIGatewayDefaultValue(key, value) {
			delete(payload, key)
		}
	}
}

func pruneAIGatewaySliceDefaultsMissingFromPeer(payload []any, peer []any) {
	for i, value := range payload {
		if i >= len(peer) {
			return
		}
		payloadMap, payloadIsMap := value.(map[string]any)
		peerMap, peerIsMap := peer[i].(map[string]any)
		if payloadIsMap && peerIsMap {
			pruneAIGatewayDefaultsMissingFromPeer(payloadMap, peerMap)
			pruneEmptyContainersMissingFromPeer(payloadMap, peerMap)
		}
	}
}

func pruneEmptyContainersMissingFromPeer(payload map[string]any, peer map[string]any) {
	for key, value := range payload {
		peerValue, peerHasKey := peer[key]

		payloadMap, payloadIsMap := value.(map[string]any)
		peerMap, peerIsMap := peerValue.(map[string]any)
		if payloadIsMap {
			if peerIsMap {
				pruneEmptyContainersMissingFromPeer(payloadMap, peerMap)
			}
			if !peerHasKey && len(payloadMap) == 0 {
				delete(payload, key)
				continue
			}
		}

		payloadSlice, payloadIsSlice := value.([]any)
		peerSlice, peerIsSlice := peerValue.([]any)
		if payloadIsSlice {
			if peerIsSlice {
				for i, child := range payloadSlice {
					if i >= len(peerSlice) {
						break
					}
					childMap, childIsMap := child.(map[string]any)
					peerChildMap, peerChildIsMap := peerSlice[i].(map[string]any)
					if childIsMap && peerChildIsMap {
						pruneEmptyContainersMissingFromPeer(childMap, peerChildMap)
					}
				}
			}
			if !peerHasKey && len(payloadSlice) == 0 {
				delete(payload, key)
			}
		}
	}
}

func projectAIGatewayPolicyConfigForComparison(
	currentCompare map[string]any,
	desiredCompare map[string]any,
	currentPayload map[string]any,
	desiredPayload map[string]any,
) {
	desiredConfig, ok := desiredPayload[FieldConfig].(map[string]any)
	if !ok {
		return
	}
	currentConfig, currentHasConfig := currentPayload[FieldConfig].(map[string]any)
	if !currentHasConfig {
		return
	}

	normalizeAIGatewayUnorderedCollections(currentConfig)
	normalizeAIGatewayUnorderedCollections(desiredConfig)
	currentCompare[FieldConfig] = projectAIGatewayPolicyConfigValue(currentConfig, desiredConfig)
	desiredCompare[FieldConfig] = desiredConfig
}

func projectAIGatewayPolicyConfigValue(current any, desired any) any {
	desiredMap, desiredIsMap := desired.(map[string]any)
	if desiredIsMap {
		if len(desiredMap) == 0 {
			return desiredMap
		}

		currentMap, currentIsMap := current.(map[string]any)
		if !currentIsMap {
			return current
		}

		projected := make(map[string]any, len(desiredMap))
		for key, desiredValue := range desiredMap {
			if currentValue, ok := currentMap[key]; ok {
				projected[key] = projectAIGatewayPolicyConfigValue(currentValue, desiredValue)
			}
		}
		return projected
	}

	desiredSlice, desiredIsSlice := desired.([]any)
	if desiredIsSlice {
		currentSlice, currentIsSlice := current.([]any)
		if !currentIsSlice {
			return current
		}

		projected := make([]any, 0, min(len(currentSlice), len(desiredSlice)))
		for i, desiredValue := range desiredSlice {
			if i >= len(currentSlice) {
				break
			}
			projected = append(projected, projectAIGatewayPolicyConfigValue(currentSlice[i], desiredValue))
		}
		return projected
	}

	return current
}

func isAIGatewayDefaultValue(key string, value any) bool {
	switch key {
	case "allow_auth_override", "audits", "payloads", "preserve_host", "failover":
		return boolValueEqual(value, false)
	case "name_header", "request_buffering", "response_buffering", "statistics", "strip_path":
		return boolValueEqual(value, true)
	case FieldACLAttributeType:
		return stringValueEqual(value, "consumer")
	case FieldDomain:
		return stringValueEqual(value, "services.ai.azure.com")
	case "https_redirect_status_code":
		return numberValueEqual(value, 426)
	case "max_payload_size":
		return numberValueEqual(value, 1048576)
	case "max_request_body_size":
		return numberValueEqual(value, 8388608)
	case "regex_priority":
		return numberValueEqual(value, 0)
	case "response_streaming":
		return stringValueEqual(value, "allow")
	case "failover_criteria":
		return stringSliceValueEqual(value, []string{"error", "timeout"})
	case FieldACLS, FieldDefaultToolACLS:
		return emptySliceValue(value)
	case "protocols":
		return stringSliceValueEqual(value, []string{"http", "https"})
	case "connect_timeout", "read_timeout", "write_timeout":
		return numberValueEqual(value, 60000)
	case "fail_timeout":
		return numberValueEqual(value, 10000)
	case "max_fails":
		return numberValueEqual(value, 0)
	case "retries":
		return numberValueEqual(value, 5)
	case "slots":
		return numberValueEqual(value, 10000)
	case "weight":
		return numberValueEqual(value, 100)
	default:
		return false
	}
}

func emptySliceValue(value any) bool {
	switch typed := value.(type) {
	case []any:
		return len(typed) == 0
	case []string:
		return len(typed) == 0
	default:
		return false
	}
}

func boolValueEqual(value any, want bool) bool {
	got, ok := value.(bool)
	return ok && got == want
}

func numberValueEqual(value any, want float64) bool {
	switch typed := value.(type) {
	case float64:
		return typed == want
	case float32:
		return float64(typed) == want
	case int:
		return float64(typed) == want
	case int64:
		return float64(typed) == want
	case int32:
		return float64(typed) == want
	default:
		return false
	}
}

func stringValueEqual(value any, want string) bool {
	got, ok := value.(string)
	return ok && got == want
}

func stringSliceValueEqual(value any, want []string) bool {
	got, ok := stringSliceFromValue(value)
	if !ok || len(got) != len(want) {
		return false
	}
	got = slices.Clone(got)
	want = slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	return slices.Equal(got, want)
}

func stringSliceFromValue(value any) ([]string, bool) {
	switch typed := value.(type) {
	case []any:
		items := make([]string, len(typed))
		for i, item := range typed {
			stringItem, ok := item.(string)
			if !ok {
				return nil, false
			}
			items[i] = stringItem
		}
		return items, true
	case []string:
		return slices.Clone(typed), true
	default:
		return nil, false
	}
}
