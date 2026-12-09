package roleceiling

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var roleID = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)
var bindingHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var inventoryPath = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

func validateRoleRequest(input Request) error {
	switch input.Role {
	case "planner", "coding", "migration", "reviewer", "release":
	default:
		return fmt.Errorf("role ceiling requires one profiled role")
	}
	if len(input.ActionJSON) == 0 || len(input.ActionJSON) > maxSelectedAction ||
		!boundedID(input.ActorID) || !boundedID(input.Bindings.RunID) || !boundedID(input.Bindings.TaskID) {
		return fmt.Errorf("role ceiling requires bounded action and task/actor identifiers")
	}
	for _, sum := range []string{input.Bindings.ContextSHA256, input.Bindings.PolicySHA256, input.Bindings.SourceSHA256} {
		if len(sum) != 64 || !bindingHash.MatchString(sum) {
			return fmt.Errorf("role ceiling requires exact declared context, policy and source digests")
		}
	}
	if input.ImplementerID != "" && (!boundedID(input.ImplementerID) || input.Role != "reviewer") {
		return fmt.Errorf("only a reviewer may supply a declared implementer identity")
	}
	if len(input.Outputs) > 32 || (len(input.Outputs) != 0 && input.Role != "coding") {
		return fmt.Errorf("only coding may supply bounded output classifications")
	}
	for i, output := range input.Outputs {
		if !validInventoryPath(output.Path) || (i > 0 && input.Outputs[i-1].Path >= output.Path) ||
			(output.Class != "production_config" && output.Class != "declared_non_production") {
			return fmt.Errorf("role ceiling output classification is invalid, duplicate or unordered")
		}
	}
	return nil
}

func boundedID(value string) bool { return len(value) <= 160 && roleID.MatchString(value) }

func validInventoryPath(p string) bool {
	return len(p) <= 4096 && inventoryPath.MatchString(p) && p != "." && p != ".." &&
		!path.IsAbs(p) && path.Clean(p) == p && !strings.HasPrefix(p, "../")
}

func digestDeclaredInputs(input Request) (string, error) {
	// The action uses its own frozen digest. Do not retain actions, path
	// names, secret handles or approval actor hints in the returned report.
	type output struct {
		Class string `json:"class"`
		Path  string `json:"path"`
	}
	value := make([]output, 0, len(input.Outputs))
	for _, item := range input.Outputs {
		value = append(value, output(item))
	}
	encoded, err := json.Marshal(struct {
		Implementer string   `json:"implementer_id"`
		Outputs     []output `json:"outputs"`
	}{input.ImplementerID, value})
	if err != nil {
		return "", err
	}
	return domainSHA("forgeos.governance.declared-role-ceiling-inputs.v1\x00", encoded), nil
}
