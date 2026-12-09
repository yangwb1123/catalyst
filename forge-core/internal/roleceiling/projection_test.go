package roleceiling

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"forgeos/forge-core/internal/capabilitygrantcontract"
)

func TestExplicitRoleCeilingRedLines(t *testing.T) {
	production := ceilingEnvironment("production")
	artifact := map[string]any{"artifact_kind": "migration_bundle", "artifact_ref": "synthetic-artifact",
		"artifact_sha256": fixtureSHA, "scope_kind": "artifact"}
	configPath := "deploy/prod/settings.yml"
	for _, scenario := range []struct {
		role, effect, rule string
		resources          []any
		implementer        string
		outputs            []ClassifiedPath
	}{
		{"planner", "repo.write", "planner_write_outside_plan_output", []any{repoTarget("cmd/main.go")}, "", nil},
		{"coding", "repo.write", "coding_cannot_write_production_configuration", []any{repoTarget(configPath)}, "", []ClassifiedPath{{"production_config", configPath}}},
		{"migration", "migration.apply", "migration_cannot_apply_production", []any{artifact, production}, "", nil},
		{"reviewer", "repo.write", "reviewer_cannot_write", []any{repoTarget("docs/review.md")}, "", nil},
		{"reviewer", "approval.decide", "reviewer_cannot_approve_own_change", []any{approvalTarget()}, "actor-fixture", nil},
		{"release", "secrets.read", "release_cannot_read_secrets", []any{secretTarget()}, "", nil},
		{"release", "target.execute", "release_cannot_execute_deployment", []any{deploymentTarget()}, "", nil},
		{"release", "release.execute", "release_cannot_execute_deployment", []any{artifact, production}, "", nil},
		{"release", "network.write", "release_cannot_execute_deployment", []any{map[string]any{
			"scope_kind": "network_origin", "host": "deploy.example.invalid", "host_kind": "dns", "port": int64(443), "scheme": "https",
		}}, "", nil},
	} {
		t.Run(scenario.role+"/"+scenario.effect, func(t *testing.T) {
			req := fixtureRequest(t, scenario.role, scenario.effect, scenario.resources...)
			req.ImplementerID, req.Outputs = scenario.implementer, scenario.outputs
			assertCeiling(t, req, ceilingBlocked, scenario.rule)
		})
	}
}

func TestRoleCeilingAbsenceAndPermissionRemainDistinct(t *testing.T) {
	known := "cmd/feature.go"
	unknown := "cmd/other.go"
	coding := fixtureRequest(t, "coding", "repo.write", repoTarget(known), repoTarget(unknown))
	coding.Outputs = []ClassifiedPath{{"declared_non_production", known}}
	assertCeiling(t, coding, ceilingUnknown, "write_path_classification_incomplete")
	coding.Outputs = append(coding.Outputs, ClassifiedPath{"declared_non_production", unknown})
	assertCeiling(t, coding, ceilingNoDenial, "no_profiled_rule_matched")
	approval := fixtureRequest(t, "reviewer", "approval.decide", approvalTarget())
	assertCeiling(t, approval, ceilingUnknown, "reviewer_independence_unestablished")
	approval.ImplementerID = "separate-declared-actor"
	assertCeiling(t, approval, ceilingNoDenial, "no_profiled_rule_matched")
	assertCeiling(t, fixtureRequest(t, "planner", "repo.write", repoTarget(planResultPath)), ceilingNoDenial, "no_profiled_rule_matched")
	command := map[string]any{"argv": []any{"synthetic-tool"}, "cwd": ".", "environment_sha256": fixtureSHA,
		"scope_kind": "command", "stdin_bytes": int64(0), "stdin_sha256": domainSHA("", nil), "timeout_ms": int64(10), "tool_snapshot_sha256": fixtureSHA}
	assertCeiling(t, fixtureRequest(t, "release", "process.exec", command), ceilingUnknown, "process_effects_not_observed")
}

func TestRoleCeilingExactActionAndReplayRejectDrift(t *testing.T) {
	req := fixtureRequest(t, "release", "secrets.read", secretTarget())
	raw := assertCeiling(t, req, ceilingBlocked, "release_cannot_read_secrets")
	if bytes.Contains(raw, []byte("synthetic-secret-handle")) {
		t.Fatal("the report persisted a secret resource handle")
	}
	var value projection
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	value.Authorization, value.CeilingStatus = "effective", ceilingNoDenial
	forged, err := seal(value)
	if err != nil || Replay(forged, req) == nil {
		t.Fatal("resealing a fake permission claim must not satisfy replay")
	}
	req.ActionJSON = append(req.ActionJSON, '\n')
	if report, err := Build(req); err == nil || report != nil {
		t.Fatal("non-canonical action was accepted")
	}
	coding := fixtureRequest(t, "coding", "repo.write", repoTarget("deploy/a.yml"))
	coding.Outputs = []ClassifiedPath{{"production_config", "deploy/a.yml"}, {"declared_non_production", "unselected.yml"}}
	if report, err := Build(coding); err == nil || report != nil {
		t.Fatal("classification of an unselected path was accepted")
	}
}

const fixtureSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func fixtureRequest(t *testing.T, role, effect string, resources ...any) Request {
	t.Helper()
	usage := map[string]any{"call_count": int64(1), "cost_usd_micros": int64(0), "input_tokens": int64(0), "network_bytes": int64(0),
		"output_bytes": int64(0), "output_tokens": int64(0), "timeout_ms": int64(10)}
	action, err := capabilitygrantcontract.CanonicalRequestedActionJSON(map[string]any{"effect_id": effect, "resources": resources, "usage": usage})
	if err != nil {
		t.Fatal(err)
	}
	return Request{ActionJSON: action, Role: role, ActorID: "actor-fixture",
		Bindings: Bindings{ContextSHA256: fixtureSHA, PolicySHA256: fixtureSHA, SourceSHA256: fixtureSHA, RunID: "fixture-run", TaskID: "fixture-task"}}
}

func assertCeiling(t *testing.T, req Request, status, rule string) []byte {
	t.Helper()
	raw, err := Build(req)
	if err != nil {
		t.Fatal(err)
	}
	var report projection
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.CeilingStatus != status || report.Rule != rule || report.Authorization != "none" ||
		report.IdentityAuthentication != "not_evaluated" || report.RuntimeEnforcement != "not_performed" ||
		len(report.ActionSHA256) != 64 || len(report.DeclaredInputsSHA256) != 64 || len(report.ReportSHA256) != 64 {
		t.Fatalf("wrong ceiling or fabricated authority: %s", strings.TrimSpace(string(raw)))
	}
	if err := Replay(raw, req); err != nil {
		t.Fatal(err)
	}
	assertCanonicalRoleWire(t, raw, report.ReportSHA256)
	return raw
}

func assertCanonicalRoleWire(t *testing.T, raw []byte, reported string) {
	t.Helper()
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(node)
	if err != nil || !bytes.Equal(raw, canonical) {
		t.Fatal("role projection is not independently reproduced in canonical key order")
	}
	node["report_sha256"] = ""
	preimage, err := json.Marshal(node)
	if err != nil || domainSHA(reportDomain, preimage) != reported {
		t.Fatal("role projection seal does not cover the exact canonical preimage")
	}
}

func repoTarget(path string) map[string]any {
	return map[string]any{"match": "exact", "path": path, "scope_kind": "repo_path"}
}

func ceilingEnvironment(class string) map[string]any {
	return map[string]any{"environment_class": class, "environment_id": "synthetic-environment",
		"environment_sha256": fixtureSHA, "scope_kind": "environment"}
}

func approvalTarget() map[string]any {
	return map[string]any{"object_kind": "approval", "object_ref": "synthetic-approval", "object_scope_sha256": fixtureSHA,
		"scope_kind": "governance_object"}
}

func secretTarget() map[string]any {
	return map[string]any{"broker_id": "fixture-broker", "secret_ref": "synthetic-secret-handle", "scope_kind": "secret_ref", "version_ref": "v1"}
}

func deploymentTarget() map[string]any {
	return map[string]any{"scope_kind": "target", "target_id": "synthetic-remote-target", "target_attestation_sha256": fixtureSHA}
}
