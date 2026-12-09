package proposalboundgrantrequestcontract

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type requestEffectDescriptor struct {
	allowed  []string
	required []string
	profile  string
}

var requestEffects = map[string]requestEffectDescriptor{
	"approval.decide":   effectDescriptor("approval_object", "governance_object"),
	"approval.request":  effectDescriptor("approval_object", "governance_object"),
	"knowledge.apply":   effectDescriptor("knowledge_object", "governance_object"),
	"knowledge.propose": effectDescriptor("knowledge_object", "governance_object"),
	"migration.apply":   multiEffectDescriptor("artifact_environment", "artifact", "environment"),
	"migration.generate": {allowed: []string{"environment", "repo_path"},
		required: []string{"repo_path"}, profile: "repo_emit_optional_environment"},
	"network.read":    effectDescriptor("network_origin", "network_origin"),
	"network.write":   effectDescriptor("network_origin", "network_origin"),
	"placement.plan":  effectDescriptor("target_query", "target_query"),
	"policy.propose":  effectDescriptor("policy_object", "governance_object"),
	"policy.write":    effectDescriptor("policy_object", "governance_object"),
	"process.exec":    effectDescriptor("command", "command"),
	"release.execute": multiEffectDescriptor("artifact_environment", "artifact", "environment"),
	"release.plan": {allowed: []string{"environment", "repo_path"},
		required: []string{"environment", "repo_path"}, profile: "environment_repo_emit"},
	"repo.read":        effectDescriptor("repo_read", "repo_path"),
	"repo.write":       effectDescriptor("repo_write_exact", "repo_path"),
	"secrets.read":     effectDescriptor("secret_ref", "secret_ref"),
	"target.execute":   effectDescriptor("target", "target"),
	"target.inventory": effectDescriptor("target_query", "target_query"),
	"target.probe":     effectDescriptor("target", "target"),
	"target.reserve":   effectDescriptor("target", "target"),
}

func effectDescriptor(profile, kind string) requestEffectDescriptor {
	return requestEffectDescriptor{allowed: []string{kind}, required: []string{kind}, profile: profile}
}

func multiEffectDescriptor(profile string, kinds ...string) requestEffectDescriptor {
	return requestEffectDescriptor{allowed: kinds, required: kinds, profile: profile}
}

func validateRequestScope(scope Scope) error {
	descriptor, exists := requestEffects[scope.EffectID]
	if !exists {
		return fmt.Errorf("unknown effect_id %q", scope.EffectID)
	}
	if scope.Allow == nil || len(scope.Allow) < 1 || len(scope.Allow) > 64 {
		return fmt.Errorf("scope allow clauses must contain 1..64 items")
	}
	if scope.Deny == nil || len(scope.Deny) > 64 {
		return fmt.Errorf("scope deny selectors must contain 0..64 items")
	}
	total, err := validateRequestAllowClauses(scope.Allow, descriptor)
	if err != nil {
		return err
	}
	if err := validateRequestDeny(scope.Deny, descriptor); err != nil {
		return err
	}
	if total+len(scope.Deny) > 256 {
		return fmt.Errorf("scope resource count exceeds 256")
	}
	return nil
}

func validateRequestAllowClauses(clauses []ScopeClause, descriptor requestEffectDescriptor) (int, error) {
	total := 0
	var previous []byte
	for index, clause := range clauses {
		if clause.Resources == nil || len(clause.Resources) < 1 || len(clause.Resources) > 32 {
			return 0, fmt.Errorf("allow clause %d resources must contain 1..32 items", index)
		}
		resources, err := decodeScopeResourceSet(clause.Resources, descriptor.allowed)
		if err != nil {
			return 0, fmt.Errorf("allow clause %d: %w", index, err)
		}
		if err := validateRequestProfile(resources, descriptor); err != nil {
			return 0, fmt.Errorf("allow clause %d: %w", index, err)
		}
		current, err := canonicalBytes(clause, maxRequestBytes)
		if err != nil || index > 0 && bytes.Compare(previous, current) >= 0 {
			return 0, fmt.Errorf("allow clauses must be strictly sorted and unique")
		}
		previous, total = current, total+len(resources)
	}
	return total, nil
}

func validateRequestDeny(raws []json.RawMessage, descriptor requestEffectDescriptor) error {
	resources, err := decodeScopeResourceSet(raws, descriptor.allowed)
	if err != nil {
		return fmt.Errorf("deny selectors: %w", err)
	}
	return validateSortedScopeMaps(resources, scopeResourceSortKey)
}

func decodeScopeResourceSet(raws []json.RawMessage, allowed []string) ([]map[string]any, error) {
	resources := make([]map[string]any, len(raws))
	for index, raw := range raws {
		resource, err := decodeRawMap(raw)
		if err != nil {
			return nil, fmt.Errorf("resource %d must be exact canonical JSON: %w", index, err)
		}
		kind, err := validateScopeResource(resource)
		if err != nil || !containsScopeString(allowed, kind) {
			return nil, fmt.Errorf("resource %d kind is invalid for effect: %w", index, err)
		}
		resources[index] = resource
	}
	if err := validateSortedScopeMaps(resources, scopeResourceSortKey); err != nil {
		return nil, err
	}
	return resources, nil
}

func validateRequestProfile(resources []map[string]any, descriptor requestEffectDescriptor) error {
	counts := scopeKindCounts(resources)
	if err := validateRequestProfileCounts(descriptor.profile, counts, len(resources)); err != nil {
		return err
	}
	if err := validateRequestProfileDetails(descriptor.profile, resources); err != nil {
		return err
	}
	for _, required := range descriptor.required {
		if counts[required] == 0 {
			return fmt.Errorf("required scope kind %q is absent", required)
		}
	}
	return nil
}

func validateRequestProfileCounts(profile string, counts map[string]int, total int) error {
	switch profile {
	case "artifact_environment":
		return requireScopeCounts(counts, total, 2, map[string]int{"artifact": 1, "environment": 1})
	case "environment_repo_emit":
		return requireScopeRepoCounts(counts, total, 1)
	case "repo_emit_optional_environment":
		return requireScopeRepoCounts(counts, total, -1)
	case "repo_read", "repo_write_exact":
		if counts["repo_path"] != total || total < 1 || total > 32 {
			return fmt.Errorf("profile requires 1..32 repo_path resources")
		}
		return nil
	default:
		return requireScopeCounts(counts, total, 1, map[string]int{scopeProfileKind(profile): 1})
	}
}

func requireScopeCounts(counts map[string]int, total, expectedTotal int, expected map[string]int) error {
	if total != expectedTotal {
		return fmt.Errorf("profile requires exactly %d resources", expectedTotal)
	}
	for kind, count := range expected {
		if counts[kind] != count {
			return fmt.Errorf("profile requires exactly %d %s resource(s)", count, kind)
		}
	}
	return nil
}

func requireScopeRepoCounts(counts map[string]int, total, environmentCount int) error {
	environments := counts["environment"]
	if environmentCount >= 0 && environments != environmentCount {
		return fmt.Errorf("profile requires exactly one environment")
	}
	if environmentCount < 0 && environments > 1 {
		return fmt.Errorf("profile permits at most one environment")
	}
	paths := counts["repo_path"]
	if paths < 1 || paths > 32 || total != paths+environments {
		return fmt.Errorf("profile requires 1..32 repo_path resources and no extras")
	}
	return nil
}

func validateRequestProfileDetails(profile string, resources []map[string]any) error {
	for _, resource := range resources {
		kind, _ := scopeString(resource, "scope_kind")
		if kind == "repo_path" && profile != "repo_read" {
			match, _ := scopeString(resource, "match")
			if match != "exact" {
				return fmt.Errorf("%s allow repo paths must be exact", profile)
			}
		}
		if kind == "governance_object" && !scopeGovernanceKindMatches(profile, resource) {
			return fmt.Errorf("governance object kind does not match %s", profile)
		}
	}
	return nil
}

func scopeGovernanceKindMatches(profile string, resource map[string]any) bool {
	kind, _ := scopeString(resource, "object_kind")
	expected := map[string]string{"approval_object": "approval", "knowledge_object": "knowledge",
		"policy_object": "policy"}[profile]
	return expected == "" || kind == expected
}

func scopeProfileKind(profile string) string {
	if profile == "approval_object" || profile == "knowledge_object" || profile == "policy_object" {
		return "governance_object"
	}
	return profile
}

func scopeKindCounts(resources []map[string]any) map[string]int {
	counts := make(map[string]int)
	for _, resource := range resources {
		kind, _ := scopeString(resource, "scope_kind")
		counts[kind]++
	}
	return counts
}

func containsScopeString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
