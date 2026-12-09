"""ADR-0131 portable Change Intake WorkIntent validation governance."""

from __future__ import annotations

import hashlib
import json
import subprocess
import sys

from architecture_decision_record_v2.document import validate_document_file
from governance_contract import ContractError, read_bounded_file
from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from governance_engineering.evidence_claim_portable import EXPECTED_SCOPE
from governance_engineering.work_intent_candidate import (
    WORK_INTENT_V1_CANDIDATE_CONTRACT,
)
from work_intent_contract import SUCCESS_MARKER


SCHEMA = "docs/contracts/work-intent-v1.schema.json"
GOLDEN = "docs/contracts/fixtures/work-intent-v1.json"
SEMANTIC_DECISION = "docs/adr/ADR-0077-authority-neutral-work-intent-v1-contract.md"
GOVERNANCE_DECISION = (
    "docs/adr/ADR-0078-work-intent-v1-proposed-candidate-governance-and-"
    "source-distribution.md"
)
ADAPTER = ".agent/skills/change-intake-orchestration.md"
SKILL = "skills/change-intake-orchestration/SKILL.md"
MANIFEST = (
    "skills/change-intake-orchestration/references/package-manifest.json"
)
CHECKER = "skills/change-intake-orchestration/scripts/check_package.py"
VALIDATOR = (
    "skills/change-intake-orchestration/scripts/validate_declared_work_intent.py"
)
DECISION = "docs/adr/ADR-0131-portable-change-intake-work-intent-validation-skill.md"
MANIFEST_SHA256 = "47bfd5f5f34c53965fc6ca45750fe911cb8dae8a7d537d5aea6901e9833ce452"
DECISION_SHA256 = "40c8352e66421356c124a9387aa36f47bc6bb7c62dbc886b46e0c52ed6f0c063"
DECISION_BODY_SHA256 = (
    "968d566229605b7151bf98e4e42155e6f1dc6e6573d0ebebec6a89e64ad4cb26"
)
DECISION_SELF_SHA256 = (
    "b13a2ae594808d439f78b2f4bcd578dc1343deaaa2e6ed49167ffa8a05a852f9"
)
EXPECTED_PACKAGE_FILES = 18
SCOPE_SHA256 = "8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c"
COMPATIBILITY_PINS = {
    SCHEMA: "3b02fab59eae8767c86caaa73d0830adcbd92825045b7f27db0c3eca5ee10e01",
    GOLDEN: "8e80553677ebf9f6548a15be4c3cb4ccc8aa6825010a20f2e890e91d1cd7ed7b",
    SEMANTIC_DECISION: (
        "f7bfbe26a4786c42c6d89666d42353fd26414097f2158e223c26f842457b06d5"
    ),
    GOVERNANCE_DECISION: (
        "af03daac138bab353ae81827317e76df241807f87eb5b32fcdd1de8bd535f363"
    ),
}

RESULT = SUCCESS_MARKER
PORTABLE_VALIDATION = {
    "delivery": "shipped_existing_proposed_work_intent_validator_and_closed_portable_skill",
    "mode": "source_distributed_existing_ADR_0077_exact_sealed_validation_only",
    "semantic_authority": "ADR-0077_only",
    "decision_status": "proposed",
    "input": {
        "source": "caller_supplied_exact_canonical_sealed_work_intent_bytes",
        "api_version": "forgeos.work-intent/v1",
        "kind": "WorkIntent",
        "explicit_eof_required": True,
        "max_input_bytes": 262_144,
        "overflow_detection_bytes": 1,
        "terminal_lf_or_whitespace": "rejected",
        "schema_alone_sufficient": False,
        "path_fixture_envelope_wrapper_union_dispatch_or_mode": "forbidden",
    },
    "result": {
        "success_exit": 0,
        "success_stdout_marker": RESULT,
        "success_stdout_framing": "marker_plus_one_lf",
        "success_stderr": "empty",
        "record_output": "none",
        "rejection_exit": 1,
        "rejection_stderr": "bounded_generic_without_input_or_semantic_detail",
        "usage_exit": 2,
        "nonzero_stdout": "discard",
    },
    "portable_package": {
        "source_distributed": True,
        "closed_manifest_required": True,
        "exact_package_files_including_manifest": EXPECTED_PACKAGE_FILES,
        "validator_argv": ["python3", "-I", "-B", VALIDATOR],
        "validator_arguments": "zero",
        "validator_input": "exact_canonical_stdin_through_explicit_eof",
        "checker_argv": ["python3", "-I", "-B", CHECKER],
        "checker_package_root_argument": "zero_or_one",
        "vendored_python_parity": "exact_six_file_ADR_0077_semantic_leaf",
        "schema_and_golden_are_exact_source_copies": True,
        "authors_defaults_repairs_sorts_inserts_digests_or_seals": False,
        "repository_environment_network_clock_identity_reference_policy_provider_model_database_subprocess_reads": False,
        "copies_catalyst_go_or_rust_runtime": False,
        "adds_kind_evaluator_producer_runtime_profile_or_route": False,
        "installs_host_skill": False,
        "python_isolation_boundary": (
            "excludes_script_current_directory_pythonpath_user_site_and_bytecode_writes_only"
        ),
        "system_site_stdlib_interpreter_startup_host_publisher": (
            "not_disabled_authenticated_or_isolated"
        ),
        "package_integrity_nofollow_unavailable_result": "exit_1_fail_closed",
        "check_to_use_atomicity": "not_provided",
    },
    "authority": {
        "structural_validation_only": True,
        "origin_requester_owner_or_publisher_authentication": False,
        "reference_resolution": False,
        "freshness_materiality_scope_cost_or_risk_assessment": False,
        "g0_closure": False,
        "planning_dag_budget_recovery_or_separation_of_duties": False,
        "registration_routing_run_journal_or_lifecycle": False,
        "approval_grant_permission_or_policy_decision": False,
        "truth_completion_execution_persistence_or_effect": False,
    },
    "attests": [],
    "persistence": "none",
}
CANONICAL_REFS = {
    "change_intake_orchestration_skill": ADAPTER,
    "change_intake_orchestration_portable_skill": SKILL,
    "change_intake_orchestration_package_manifest": MANIFEST,
    "change_intake_orchestration_portable_decision": DECISION,
}
REFERENCE_IMPLEMENTATION = {
    "ref": "skills/change-intake-orchestration",
    "projection": (
        "source_distributed_closed_existing_ADR_0077_exact_sealed_validator_"
        "without_authorship_intake_runtime_route_or_authority"
    ),
}
NON_CAPABILITY = (
    "Portable Change Intake Orchestration validates only one already-authored "
    "caller-supplied exact sealed WorkIntent v1 declaration; it authors defaults "
    "normalizes repairs reseals registers routes approves persists or executes "
    "nothing, authenticates no origin requester owner publisher host interpreter "
    "or principal, resolves no Claim Evidence artifact snapshot or other reference, "
    "determines no freshness materiality scope Cost Risk or truth, closes no G0, "
    "constructs no plan DAG budget recovery or separation of duties, creates no Run "
    "RunJournal lifecycle Approval Grant permission policy decision persistence or "
    "effect, installs no host Skill, provides no atomic check-to-use binding, adds no "
    "kind evaluator producer runtime profile or route, and does not complete the "
    "change-intake-orchestration parent capability"
)
VENDOR_MODULES = (
    "__init__.py", "codec.py", "constants.py", "fixture.py", "record.py", "shape.py",
)
SKILL_MARKERS = (
    "python3 -I -B scripts/check_package.py",
    "python3 -I -B scripts/validate_declared_work_intent.py",
    "no arguments", "explicit EOF", "byte N+1",
    "Do not use to author, infer, normalize, repair, reseal",
)
ADAPTER_MARKERS = (
    "ADR-0131 portable branch",
    "python3 -I -B scripts/check_package.py",
    "python3 -I -B scripts/validate_declared_work_intent.py",
    "零参数", "explicit EOF", "不完成 change intake",
)


def _mapping(value):
    return value if isinstance(value, dict) else {}


def registry_issues(data, path):
    issues = []
    if data.get("version") != ACTIVE_REGISTRY_VERSION:
        issues.append(f"{path}: portable Change Intake requires Registry v{ACTIVE_REGISTRY_VERSION}")
    if data.get("change_intake_orchestration_portable_validation") != PORTABLE_VALIDATION:
        issues.append(f"{path}: portable Change Intake validation contract drifted")
    if data.get("work_intent_v1_candidate_contract") != WORK_INTENT_V1_CANDIDATE_CONTRACT:
        issues.append(f"{path}: existing WorkIntent candidate semantics drifted")
    scope = data.get("scope")
    if scope != EXPECTED_SCOPE:
        issues.append(f"{path}: portable Change Intake must not expand runtime scope")
    if isinstance(scope, dict):
        encoded = json.dumps(scope, ensure_ascii=False, separators=(",", ":"),
                             sort_keys=True).encode()
        if hashlib.sha256(encoded).hexdigest() != SCOPE_SHA256:
            issues.append(f"{path}: complete scope digest drifted")
        flattened = [str(item).lower() for value in scope.values()
                     if isinstance(value, list) for item in value]
        if any("work_intent" in item or "workintent" in item or
               "change_intake" in item for item in flattened):
            issues.append(f"{path}: WorkIntent or Change Intake entered runtime scope")
    refs = _mapping(data.get("canonical_refs"))
    issues.extend(f"{path}: canonical_refs.{field} drifted"
                  for field, value in CANONICAL_REFS.items()
                  if refs.get(field) != value)
    pins = _mapping(data.get("contract_pins"))
    if pins.get("change_intake_orchestration_package_manifest_sha256") != MANIFEST_SHA256:
        issues.append(f"{path}: portable Change Intake manifest pin drifted")
    implementations = _mapping(data.get("reference_implementations"))
    if implementations.get("change_intake_orchestration_portable_skill") != REFERENCE_IMPLEMENTATION:
        issues.append(f"{path}: portable Change Intake implementation drifted")
    if NON_CAPABILITY not in (data.get("non_capabilities") or []):
        issues.append(f"{path}: portable Change Intake non-capability drifted")
    return issues


def package_issues(repo_root):
    manifest = repo_root / MANIFEST
    try:
        raw = read_bounded_file(manifest, label=MANIFEST)
        value = json.loads(raw)
    except (OSError, ContractError, UnicodeDecodeError, json.JSONDecodeError) as error:
        return [f"{manifest}: cannot validate package manifest: {error}"]
    issues = []
    if hashlib.sha256(raw).hexdigest() != MANIFEST_SHA256:
        issues.append(f"{manifest}: package manifest pin drifted")
    files = value.get("files") if isinstance(value, dict) else None
    if not isinstance(files, list) or len(files) + 1 != EXPECTED_PACKAGE_FILES:
        issues.append(f"{manifest}: exact package file count drifted")
    try:
        result = subprocess.run(
            [sys.executable, "-I", "-B", str(repo_root / CHECKER),
             str(repo_root / "skills/change-intake-orchestration")],
            cwd=repo_root, capture_output=True, check=False, timeout=30,
        )
    except (OSError, subprocess.SubprocessError) as error:
        return issues + [f"{repo_root / CHECKER}: package checker failed: {error}"]
    if result.returncode:
        issues.append(f"{repo_root / CHECKER}: package checker rejected")
    return issues


def compatibility_issues(repo_root):
    issues = []
    for relative, digest in COMPATIBILITY_PINS.items():
        try:
            raw = read_bounded_file(repo_root / relative, label=relative)
        except (OSError, ContractError) as error:
            issues.append(f"{relative}: cannot validate compatibility pin: {error}")
            continue
        if hashlib.sha256(raw).hexdigest() != digest:
            issues.append(f"{relative}: WorkIntent compatibility pin drifted")
    pairs = (
        ("references/work-intent-v1.schema.json", SCHEMA),
        ("references/fixtures/work-intent-v1.json", GOLDEN),
    )
    for target, source in pairs:
        packaged = repo_root / "skills/change-intake-orchestration" / target
        try:
            if packaged.read_bytes() != (repo_root / source).read_bytes():
                issues.append(f"{packaged}: packaged semantic artifact is not exact")
        except OSError as error:
            issues.append(f"{packaged}: cannot compare semantic artifact: {error}")
    return issues


def vendor_issues(repo_root):
    source = repo_root / "harness/work_intent_contract"
    vendor = (repo_root / "skills/change-intake-orchestration/scripts/_vendor/"
              "work_intent_contract")
    issues = []
    for relative in VENDOR_MODULES:
        try:
            if (source / relative).read_bytes() != (vendor / relative).read_bytes():
                issues.append(f"{vendor / relative}: vendored WorkIntent leaf drifted")
        except OSError as error:
            issues.append(f"{vendor / relative}: cannot compare semantic leaf: {error}")
    return issues


def detector_issues(agent_root):
    from engineering_detector_check import detector_index
    detectors = detector_index(agent_root, "engineering/detectors.yml")
    detector = detectors.get("governance.change_intake_orchestration_portable_package")
    if not isinstance(detector, dict):
        return ["portable Change Intake package detector is missing"]
    issues = []
    if _mapping(detector.get("implementation")).get("argv") != [
            "python3", "-I", "-B", CHECKER]:
        issues.append("portable Change Intake detector argv drifted")
    invocation = _mapping(detector.get("invocation"))
    if detector.get("state") != "shadow" or invocation.get("load_bearing") is not False:
        issues.append("portable Change Intake detector must remain checker-only shadow")
    tests = _mapping(detector.get("tests"))
    if _mapping(tests.get("positive")).get("contains") != "test_valid_closed_package":
        issues.append("portable Change Intake positive detector test drifted")
    if _mapping(tests.get("negative")).get("contains") != "test_missing_descriptor_primitives_fail_closed":
        issues.append("portable Change Intake negative detector test drifted")
    for candidate in detectors.values():
        command = " ".join(_mapping(candidate.get("implementation")).get("argv") or [])
        if VALIDATOR in command:
            issues.append("portable WorkIntent validator cannot be a detector")
    return issues


def skill_issues(repo_root):
    issues = []
    for relative, markers in ((SKILL, SKILL_MARKERS), (ADAPTER, ADAPTER_MARKERS)):
        try:
            text = read_bounded_file(repo_root / relative, label=relative).decode()
        except (OSError, ContractError, UnicodeDecodeError) as error:
            issues.append(f"{relative}: cannot validate Skill markers: {error}")
            continue
        issues.extend(f"{relative}: missing portable marker {marker!r}"
                      for marker in markers if marker not in text)
    return issues


def wiring_issues(agent_root):
    from engineering_check_support import load_yaml
    activation, a_error = load_yaml(agent_root / "engineering/activation.yml")
    routes, r_error = load_yaml(agent_root / "engineering/context-routes.yml")
    disciplines, d_error = load_yaml(agent_root / "engineering/disciplines.yml")
    if a_error or r_error or d_error:
        return ["portable Change Intake Agent Engineering wiring is unreadable"]
    refs = _mapping(activation.get("canonical_extension_refs"))
    issues = [f"activation canonical_extension_refs.{field} drifted"
              for field, value in CANONICAL_REFS.items() if refs.get(field) != value]
    route_map = {route.get("id"): route for route in routes.get("routes") or []}
    portable_routes = {route_id for route_id, route in route_map.items()
                       if SKILL in {item.get("ref") for item in route.get("include") or []}}
    if portable_routes:
        issues.append("portable Change Intake Skill cannot enter a context route")
    adapter_routes = {route_id for route_id, route in route_map.items()
                      if ADAPTER in {item.get("ref") for item in route.get("include") or []}}
    if adapter_routes != {"governance", "architecture-boundary"}:
        issues.append("repository Change Intake adapter route set drifted")
    by_id = {item.get("id"): item for item in disciplines.get("disciplines") or []}
    required = (("tool", "skills/change-intake-orchestration"),
                ("contract", ADAPTER), ("contract", SKILL))
    for discipline, asset in required:
        if asset not in (_mapping(by_id.get(discipline)).get("assets") or []):
            issues.append(f"portable Change Intake {discipline} asset missing")
    for discipline in ("context", "memory", "planning", "loop", "state"):
        assets = _mapping(by_id.get(discipline)).get("assets") or []
        if SKILL in assets or "skills/change-intake-orchestration" in assets:
            issues.append(f"portable Change Intake cannot enter {discipline} assets")
    return issues


def adr_issues(repo_root):
    path = repo_root / DECISION
    try:
        raw = read_bounded_file(path, label=DECISION)
        metadata = validate_document_file(path)
        normalized = " ".join(raw.decode().split())
    except (OSError, ContractError, UnicodeDecodeError, ValueError) as error:
        return [f"{path}: ADR-0131 validation failed: {error}"]
    issues = []
    if hashlib.sha256(raw).hexdigest() != DECISION_SHA256:
        issues.append(f"{path}: ADR-0131 physical pin drifted")
    expected = {
        "status": "proposed", "acceptance_id": None,
        "accepted_at_unix_ms": None, "body_sha256": DECISION_BODY_SHA256,
        "self_sha256": DECISION_SELF_SHA256,
    }
    issues.extend(f"{path}: ADR-0131 {field} drifted" for field, value in expected.items()
                  if metadata.get(field) != value)
    markers = (
        "zero-argument stdin validation", "262,144-byte limit",
        "does not atomically bind a separately started validator",
        "does not create or repair declarations", "Keep this ADR Proposed",
    )
    issues.extend(f"{path}: missing ADR-0131 marker {marker!r}"
                  for marker in markers if marker not in normalized)
    return issues


def integration_issues(data, path, repo_root, agent_root):
    issues = registry_issues(data, path)
    issues.extend(package_issues(repo_root))
    issues.extend(compatibility_issues(repo_root))
    issues.extend(vendor_issues(repo_root))
    issues.extend(detector_issues(agent_root))
    issues.extend(skill_issues(repo_root))
    issues.extend(wiring_issues(agent_root))
    issues.extend(adr_issues(repo_root))
    return issues
