package authorizedtransactionspeccontract

import (
	"bytes"
	"strings"
)

func scopeCovered(grant, action map[string]any) bool {
	scope := object(grant, "scope")
	if stringField(scope, "effect_id") != stringField(action, "effect_id") {
		return false
	}
	resources := array(action, "resources")
	if anySelectorMatches(array(scope, "deny"), resources) {
		return false
	}
	for _, clauseValue := range array(scope, "allow") {
		selectors := array(clauseValue.(map[string]any), "resources")
		if clauseCoversAction(stringField(scope, "effect_id"), selectors, resources) {
			return true
		}
	}
	return false
}

func clauseCoversAction(effectID string, selectors, resources []any) bool {
	if !allResourcesCovered(selectors, resources) {
		return false
	}
	return effectID != "migration.generate" || !containsResourceKind(selectors, "environment") ||
		containsResourceKind(resources, "environment")
}

func containsResourceKind(resources []any, target string) bool {
	for _, value := range resources {
		if stringField(value.(map[string]any), "scope_kind") == target {
			return true
		}
	}
	return false
}

func anySelectorMatches(selectors, resources []any) bool {
	for _, selectorValue := range selectors {
		selector := selectorValue.(map[string]any)
		for _, resourceValue := range resources {
			if resourceMatches(selector, resourceValue.(map[string]any)) {
				return true
			}
		}
	}
	return false
}

func allResourcesCovered(selectors, resources []any) bool {
	for _, resourceValue := range resources {
		covered := false
		for _, selectorValue := range selectors {
			if resourceMatches(selectorValue.(map[string]any), resourceValue.(map[string]any)) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func resourceMatches(selector, resource map[string]any) bool {
	kind := stringField(selector, "scope_kind")
	if kind != stringField(resource, "scope_kind") {
		return false
	}
	if kind == "repo_path" {
		return repoPathMatches(selector, resource)
	}
	left, leftErr := canonicalBytes(selector, maxProjectionBytes)
	right, rightErr := canonicalBytes(resource, maxProjectionBytes)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

func repoPathMatches(selector, resource map[string]any) bool {
	selectorPath := stringField(selector, "path")
	resourcePath := stringField(resource, "path")
	if stringField(selector, "match") == "exact" {
		return selectorPath == resourcePath
	}
	return selectorPath == "." || resourcePath == selectorPath ||
		strings.HasPrefix(resourcePath, selectorPath+"/")
}
