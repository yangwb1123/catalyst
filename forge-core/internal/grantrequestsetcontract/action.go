package grantrequestsetcontract

import (
	"bytes"
	"encoding/json"
	"fmt"

	grant "forgeos/forge-core/internal/capabilitygrantcontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

func validateAction(raw json.RawMessage) (map[string]any, error) {
	action, err := rawObject(raw, "RequestedAction")
	if err != nil {
		return nil, err
	}
	encoded, err := grant.CanonicalRequestedActionJSON(action)
	if err != nil {
		return nil, fmt.Errorf("RequestedAction is invalid: %w", err)
	}
	if !bytes.Equal(encoded, raw) {
		return nil, fmt.Errorf("RequestedAction differs from canonical ADR-0056 bytes")
	}
	return action, nil
}

func actionDigest(action map[string]any) (string, error) {
	return grant.RequestedActionSHA256(action)
}

func validateActionScope(scope pb.Scope, action map[string]any) error {
	if action["effect_id"] != scope.EffectID {
		return fmt.Errorf("RequestedAction effect differs from request scope")
	}
	resources, ok := action["resources"].([]any)
	if !ok {
		return fmt.Errorf("RequestedAction resources are invalid")
	}
	requested, err := objectSlice(resources, "RequestedAction resources")
	if err != nil {
		return err
	}
	if denied(scope.Deny, requested) {
		return fmt.Errorf("RequestedAction resources are denied by request scope")
	}
	for _, clause := range scope.Allow {
		declared, err := rawResourceSlice(clause.Resources)
		if err != nil {
			return err
		}
		if clauseCovers(scope.EffectID, declared, requested) {
			return nil
		}
	}
	return fmt.Errorf("RequestedAction resources are outside request scope")
}

func objectSlice(values []any, label string) ([]map[string]any, error) {
	result := make([]map[string]any, len(values))
	for index, value := range values {
		member, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s[%d] must be an object", label, index)
		}
		result[index] = member
	}
	return result, nil
}

func rawResourceSlice(values []json.RawMessage) ([]map[string]any, error) {
	result := make([]map[string]any, len(values))
	for index, raw := range values {
		member, err := rawObject(raw, fmt.Sprintf("scope resource[%d]", index))
		if err != nil {
			return nil, err
		}
		result[index] = member
	}
	return result, nil
}

func denied(values []json.RawMessage, requested []map[string]any) bool {
	declared, err := rawResourceSlice(values)
	if err != nil {
		return true
	}
	for _, deniedResource := range declared {
		for _, resource := range requested {
			if resourceCovers(deniedResource, resource) {
				return true
			}
		}
	}
	return false
}

func clauseCovers(effect string, declared, requested []map[string]any) bool {
	if effect == "migration.generate" && hasEnvironment(declared) != hasEnvironment(requested) {
		return false
	}
	for _, resource := range requested {
		covered := false
		for _, candidate := range declared {
			covered = covered || resourceCovers(candidate, resource)
		}
		if !covered {
			return false
		}
	}
	return true
}

func hasEnvironment(values []map[string]any) bool {
	for _, value := range values {
		if value["scope_kind"] == "environment" {
			return true
		}
	}
	return false
}

func resourceCovers(declared, requested map[string]any) bool {
	if declared["scope_kind"] != requested["scope_kind"] {
		return false
	}
	if declared["scope_kind"] != "repo_path" {
		return canonicalEqual(declared, requested)
	}
	match, _ := declared["match"].(string)
	left, _ := declared["path"].(string)
	right, _ := requested["path"].(string)
	requestedMatch, _ := requested["match"].(string)
	if match == "exact" {
		return requestedMatch == "exact" && left == right
	}
	return left == "." || right == left || bytes.HasPrefix([]byte(right), []byte(left+"/"))
}
