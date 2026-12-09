package proposalboundgrantrequestcontract

import (
	"fmt"
	"strings"
)

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func validateScopeResource(resource map[string]any) (string, error) {
	kind, err := scopeString(resource, "scope_kind")
	if err != nil {
		return "", err
	}
	validators := map[string]func(map[string]any) error{
		"artifact": validateArtifactScopeResource, "command": validateCommandScopeResource,
		"environment":       validateEnvironmentScopeResource,
		"governance_object": validateGovernanceScopeResource,
		"network_origin":    validateNetworkScopeResource, "repo_path": validateRepoPathScopeResource,
		"secret_ref": validateSecretScopeResource, "target": validateTargetScopeResource,
		"target_query": validateTargetQueryScopeResource,
	}
	validator, exists := validators[kind]
	if !exists {
		return "", fmt.Errorf("unsupported scope_kind %q", kind)
	}
	if err := validator(resource); err != nil {
		return "", fmt.Errorf("%s resource: %w", kind, err)
	}
	return kind, nil
}

func validateArtifactScopeResource(node map[string]any) error {
	if !exactKeys(node, "artifact_kind", "artifact_ref", "artifact_sha256", "scope_kind") ||
		scopeLiteral(node, "scope_kind", "artifact") != nil {
		return fmt.Errorf("artifact resource fields are invalid")
	}
	kind, kindErr := scopeString(node, "artifact_kind")
	reference, refErr := scopeString(node, "artifact_ref")
	hash, hashErr := scopeString(node, "artifact_sha256")
	if kindErr != nil || refErr != nil || hashErr != nil ||
		scopeText(kind, "artifact_kind", 160) != nil ||
		scopeText(reference, "artifact_ref", 4096) != nil || !lowerHash(hash) {
		return fmt.Errorf("artifact identity is invalid")
	}
	return nil
}

func validateCommandScopeResource(node map[string]any) error {
	if !exactKeys(node, "argv", "cwd", "environment_sha256", "scope_kind", "stdin_bytes",
		"stdin_sha256", "timeout_ms", "tool_snapshot_sha256") ||
		scopeLiteral(node, "scope_kind", "command") != nil {
		return fmt.Errorf("command resource fields are invalid")
	}
	if err := validateScopeArgv(node); err != nil {
		return err
	}
	cwd, err := scopeString(node, "cwd")
	if err != nil || scopeCanonicalPath(cwd, "cwd", true) != nil {
		return fmt.Errorf("cwd must be a canonical repo-relative path")
	}
	return validateScopeCommandBounds(node)
}

func validateScopeArgv(node map[string]any) error {
	values, err := scopeArray(node, "argv")
	if err != nil || len(values) < 1 || len(values) > 64 {
		return fmt.Errorf("argv item count must be 1..64")
	}
	total := 0
	for index, value := range values {
		argument, ok := value.(string)
		if !ok || scopeText(argument, "argv", 4096) != nil {
			return fmt.Errorf("argv item %d must be non-empty bounded text", index)
		}
		total += len(argument)
	}
	if total > 32768 {
		return fmt.Errorf("argv total bytes exceed 32768")
	}
	return nil
}

func validateScopeCommandBounds(node map[string]any) error {
	for _, key := range []string{"environment_sha256", "stdin_sha256", "tool_snapshot_sha256"} {
		value, err := scopeString(node, key)
		if err != nil || !lowerHash(value) {
			return fmt.Errorf("%s must be a lowercase SHA-256", key)
		}
	}
	stdinBytes, err := scopeInt(node, "stdin_bytes")
	if err != nil || stdinBytes < 0 {
		return fmt.Errorf("stdin_bytes must be non-negative")
	}
	stdinHash, _ := scopeString(node, "stdin_sha256")
	if stdinBytes == 0 && stdinHash != emptySHA256 {
		return fmt.Errorf("zero-byte stdin must bind SHA256(empty)")
	}
	timeout, err := scopeInt(node, "timeout_ms")
	if err != nil {
		return err
	}
	return scopeBoundedInt(timeout, "timeout_ms", 1, 86400000)
}

func validateEnvironmentScopeResource(node map[string]any) error {
	if !exactKeys(node, "environment_class", "environment_id", "environment_sha256", "scope_kind") ||
		scopeLiteral(node, "scope_kind", "environment") != nil {
		return fmt.Errorf("environment resource fields are invalid")
	}
	class, classErr := scopeString(node, "environment_class")
	id, idErr := scopeString(node, "environment_id")
	hash, hashErr := scopeString(node, "environment_sha256")
	if classErr != nil || scopeEnum(class, "environment_class", "development", "production", "staging", "test") != nil {
		return fmt.Errorf("environment_class is unsupported")
	}
	if idErr != nil || hashErr != nil || scopeText(id, "environment_id", 160) != nil || !lowerHash(hash) {
		return fmt.Errorf("environment identity is invalid")
	}
	return nil
}

func validateGovernanceScopeResource(node map[string]any) error {
	if !exactKeys(node, "object_kind", "object_ref", "object_scope_sha256", "scope_kind") ||
		scopeLiteral(node, "scope_kind", "governance_object") != nil {
		return fmt.Errorf("governance resource fields are invalid")
	}
	kind, err := scopeString(node, "object_kind")
	if err != nil || scopeEnum(kind, "object_kind", "approval", "knowledge", "policy") != nil {
		return fmt.Errorf("object_kind is unsupported")
	}
	return validateScopeTextAndHash(node, []string{"object_ref"}, "object_scope_sha256")
}

func validateNetworkScopeResource(node map[string]any) error {
	if !exactKeys(node, "host", "host_kind", "port", "scheme", "scope_kind") ||
		scopeLiteral(node, "scope_kind", "network_origin") != nil {
		return fmt.Errorf("network resource fields are invalid")
	}
	host, hostErr := scopeString(node, "host")
	kind, kindErr := scopeString(node, "host_kind")
	if hostErr != nil || kindErr != nil || scopeHost(host, kind) != nil {
		return fmt.Errorf("host and host_kind must form a canonical origin host")
	}
	scheme, err := scopeString(node, "scheme")
	if err != nil || scopeEnum(scheme, "scheme", "http", "https") != nil {
		return fmt.Errorf("scheme must be http or https")
	}
	port, err := scopeInt(node, "port")
	if err != nil {
		return err
	}
	return scopeBoundedInt(port, "port", 1, 65535)
}

func validateRepoPathScopeResource(node map[string]any) error {
	if !exactKeys(node, "match", "path", "scope_kind") || scopeLiteral(node, "scope_kind", "repo_path") != nil {
		return fmt.Errorf("repo_path resource fields are invalid")
	}
	match, err := scopeString(node, "match")
	if err != nil || scopeEnum(match, "match", "exact", "subtree") != nil {
		return fmt.Errorf("repo path match must be exact or subtree")
	}
	value, err := scopeString(node, "path")
	if err != nil {
		return err
	}
	return scopeCanonicalPath(value, "repo path", match == "subtree")
}

func validateSecretScopeResource(node map[string]any) error {
	if !exactKeys(node, "broker_id", "scope_kind", "secret_ref", "version_ref") ||
		scopeLiteral(node, "scope_kind", "secret_ref") != nil {
		return fmt.Errorf("secret resource fields are invalid")
	}
	for _, key := range []string{"secret_ref", "version_ref"} {
		value, err := scopeString(node, key)
		if err != nil || scopeText(value, key, 4096) != nil {
			return fmt.Errorf("%s must be non-empty bounded text", key)
		}
	}
	broker, err := scopeString(node, "broker_id")
	if err != nil || scopeText(broker, "broker_id", 160) != nil {
		return fmt.Errorf("broker_id must be non-empty bounded text")
	}
	version, _ := scopeString(node, "version_ref")
	if !scopeSecretVersion(version) {
		return fmt.Errorf("version_ref must use the exact ASCII v1 lexical form")
	}
	alias := strings.ToLower(version)
	if alias == "latest" || alias == "current" || alias == "active" {
		return fmt.Errorf("version_ref must be immutable and exact")
	}
	return nil
}

func scopeSecretVersion(value string) bool {
	if len(value) == 0 || len(value) > 4096 || !scopeASCIIAlphanumeric(value[0]) {
		return false
	}
	for index := 1; index < len(value); index++ {
		character := value[index]
		if !scopeASCIIAlphanumeric(character) && !strings.ContainsRune("._:/@+-", rune(character)) {
			return false
		}
	}
	return true
}

func scopeASCIIAlphanumeric(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func validateTargetScopeResource(node map[string]any) error {
	if !exactKeys(node, "scope_kind", "target_attestation_sha256", "target_id") ||
		scopeLiteral(node, "scope_kind", "target") != nil {
		return fmt.Errorf("target resource fields are invalid")
	}
	id, idErr := scopeString(node, "target_id")
	hash, hashErr := scopeString(node, "target_attestation_sha256")
	if idErr != nil || hashErr != nil || scopeText(id, "target_id", 160) != nil || !lowerHash(hash) {
		return fmt.Errorf("target identity is invalid")
	}
	return nil
}

func validateTargetQueryScopeResource(node map[string]any) error {
	if !exactKeys(node, "query_ref", "query_sha256", "scope_kind") ||
		scopeLiteral(node, "scope_kind", "target_query") != nil {
		return fmt.Errorf("target_query resource fields are invalid")
	}
	return validateScopeTextAndHash(node, []string{"query_ref"}, "query_sha256")
}

func validateScopeTextAndHash(node map[string]any, textKeys []string, hashKey string) error {
	for _, key := range textKeys {
		value, err := scopeString(node, key)
		if err != nil || scopeText(value, key, 4096) != nil {
			return fmt.Errorf("%s must be non-empty bounded text", key)
		}
	}
	hash, err := scopeString(node, hashKey)
	if err != nil || !lowerHash(hash) {
		return fmt.Errorf("%s must be a lowercase SHA-256", hashKey)
	}
	return nil
}
