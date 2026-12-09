package transactionpreflight

import (
	"fmt"
	"sort"

	"forgeos/forge-core/internal/approvalrecordcontract"
	"forgeos/forge-core/internal/capabilitygrantcontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

type selectedUpstream struct {
	closure *pb.Closure
	paths   []string
	mode    string
}

func decodeUpstream(raw []byte, evaluated int64) (selectedUpstream, error) {
	if len(raw) == 0 || len(raw) > maxUpstreamBytes {
		return selectedUpstream{}, fmt.Errorf("required upstream closure exceeds its byte profile")
	}
	closure, err := pb.DecodeClosure(raw)
	if err != nil {
		return selectedUpstream{}, fmt.Errorf("proposal/Grant/ATS closure is invalid: %w", err)
	}
	ats := &closure.ATSProjectionClosure
	task := ats.Transaction.TaskBinding
	if task.TargetID != nil || task.AttemptID != nil ||
		(task.EnvironmentClass != "local" && task.EnvironmentClass != "test" &&
			task.EnvironmentClass != "development") {
		return selectedUpstream{}, fmt.Errorf("only a local pre-attempt non-production profile is supported")
	}
	if err = requireDeclaredValidity(closure, evaluated); err != nil {
		return selectedUpstream{}, err
	}
	paths, mode, err := selectedPaths(ats.RequestedAction)
	return selectedUpstream{closure: closure, paths: paths, mode: mode}, err
}

func selectedPaths(raw []byte) ([]string, string, error) {
	action, err := capabilitygrantcontract.DecodeCanonicalRequestedAction(raw)
	if err != nil {
		return nil, "", fmt.Errorf("requested action is invalid: %w", err)
	}
	var mode string
	switch action["effect_id"] {
	case "repo.read":
		mode = ReadOnly
	case "repo.write":
		mode = ReplaceMode
	default:
		return nil, "", fmt.Errorf("only exact repository reads or replacements are supported")
	}
	paths := make([]string, 0, maxRows)
	for _, item := range action["resources"].([]any) {
		resource := item.(map[string]any)
		name, ok := resource["path"].(string)
		if resource["scope_kind"] != "repo_path" || resource["match"] != "exact" ||
			!ok || !boundedPath(name) {
			return nil, "", fmt.Errorf("requested action is not composed of bounded exact paths")
		}
		paths = append(paths, name)
	}
	sort.Strings(paths)
	return paths, mode, nil
}

func requireDeclaredValidity(closure *pb.Closure, evaluated int64) error {
	ats := &closure.ATSProjectionClosure
	grant, err := capabilitygrantcontract.DecodeCanonicalGrant(ats.CapabilityGrant)
	if err != nil || grant["issuance_phase"] != "plan_finalization" {
		return fmt.Errorf("only an exact plan-finalization Grant declaration is supported")
	}
	if !atDeclaredTime(grant, evaluated) {
		return fmt.Errorf("comparison time is outside the declared Grant validity")
	}
	for _, raw := range ats.ApprovalRecords {
		record, err := approvalrecordcontract.DecodeCanonicalRecord(raw)
		if err != nil || !atDeclaredTime(record, evaluated) {
			return fmt.Errorf("comparison time is outside declared ApprovalRecord validity")
		}
		if len(record["conditions"].([]any)) != 0 || len(record["risk_acceptance_refs"].([]any)) != 0 {
			return fmt.Errorf("conditional or risk-bearing approvals are outside this preflight profile")
		}
	}
	return nil
}

func atDeclaredTime(document map[string]any, evaluated int64) bool {
	window, ok := document["validity"].(map[string]any)
	if !ok || evaluated < 0 {
		return false
	}
	issued, issuedOK := window["issued_at_unix_ms"].(int64)
	start, startOK := window["not_before_unix_ms"].(int64)
	end, endOK := window["expires_at_unix_ms"].(int64)
	revoked, hasRevocation := window["revoked_at_unix_ms"].(int64)
	return issuedOK && startOK && endOK && issued <= evaluated && start <= evaluated &&
		evaluated < end && (!hasRevocation || evaluated < revoked)
}
