"""ADR-0136/0137 GrantRequestSet v1 candidate governance."""
from __future__ import annotations

import hashlib
import json
import stat

from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from architecture_decision_record_v2 import validate_document_bytes
from engineering_check_support import (
    load_yaml, optional_package_manifest_issues, physical_manifest_issues,
    proposed_adr_issues, read_regular_file, real_directory,
    source_reference_closure_issues,
)
from grant_request_set_contract import load_golden
from grant_request_set_contract.constants import SUCCESS_MARKER
from proposal_bound_grant_request_contract.constants import ATTESTATION_FIELDS
from .evidence_claim_portable import EXPECTED_SCOPE

SEMANTIC_DECISION = "docs/adr/ADR-0136-grant-request-set-proposal-bound-structural-aggregation-v1.md"
GOVERNANCE_DECISION = "docs/adr/ADR-0137-grant-request-set-governance-registry-v43.md"
SCHEMA = "docs/contracts/grant-request-set-v1.schema.json"
GOLDEN = "docs/contracts/fixtures/grant-request-set-v1.json"
PYTHON_PACKAGE = "harness/grant_request_set_contract"
CHECKER = "harness/grant_request_set_contract_check.py"
PYTHON_TEST = "harness/test_grant_request_set_contract.py"
GOVERNANCE_MODULE = "harness/governance_engineering/grant_request_set_candidate.py"
GOVERNANCE_TEST = "harness/governance_engineering/test_grant_request_set_candidate.py"
GO_PACKAGE = "forge-core/internal/grantrequestsetcontract"
RUST_PACKAGE = "forge-runtime/crates/domain/src/grant_request_set_contract"
RUST_REGISTRATION = "forge-runtime/crates/domain/src/lib.rs"
SCAFFOLD_STATE = ".agent/scaffold-state.json"
CATALYST_REPOSITORY_FLAVOR = "catalyst_source"
SCAFFOLDED_REPOSITORY_FLAVOR = "scaffolded_project"
ROUTE_INCLUSION_SHA256 = "ff3794e9b7f3ce33cdf2a4154caa44ff99b91c0347d069ecb68662d2b1a3a144"
SCOPE_SHA256 = "8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c"
SEMANTIC_DECISION_SHA256 = "fd185338c4cdff3371f8f079f08b229f5a45d73e5f3bd16bdf0b5e59c73b803a"
SEMANTIC_DECISION_BODY_SHA256 = "b1bfad0f7ebb433f38b8a8e27ce781a82aee646696ff06ddc1b63c79df26042e"
SEMANTIC_DECISION_SELF_SHA256 = "4232b6f21a83c8838fad224751b4b8113f3e0802106835d585ad087262673a1a"
GOVERNANCE_DECISION_SHA256 = "f77dec6be03a544d5c2e16238b9eb5e991ea6de83e1126f4cbb6af21d11243f7"
GOVERNANCE_DECISION_BODY_SHA256 = "3cd7bcf2e7e787a0fd6d9a606070f4dac8bc5120289da1e6fce7e32aac9591f3"
GOVERNANCE_DECISION_SELF_SHA256 = "f23746358056678ec808ba8bcfc5529fb8b791192c7fd24c815c6c700675dc2e"
SCHEMA_SHA256 = "4974a71a44023fce63446697cc17670e7f3901493ce2728221ac281bce076722"
GOLDEN_SHA256 = "2e92ba76e78767f1d96ff5ebded40349eea5d08838472791368ce7dfbf256886"
SET_SHA256 = "eed88e1d6a9abd92d8b65a9c5a281e667c6ddf06028caa822ecae7634dbb6f4d"
PYTHON_PACKAGE_MANIFEST_SHA256 = "e3d77294ca7a99ea7fb21a7c61ef5fed53883245e8bfd98558f27d07e836a995"
PYTHON_MANIFEST_SHA256 = "32cc7d5a8cb39b0e4fb7d461708c3c25a085020f09ea47326429b0a134febf63"
CORE_MANIFEST_SHA256 = "0aad48d0f6c5347e90dc9afa5e956a3d59d3ac91724bc5219da4c8fcb1e81e83"
GO_MANIFEST_SHA256 = "5cb8d3f494aae5d735a50023379f5e15dde0ff94f9789db0fd916d5137ecf6fa"
RUST_MODULE_MANIFEST_SHA256 = "54396b0057c07c4036fdea7f43649dde3ff06080885d184132ddedf59e7e36ff"

ENTRY_SHA256 = {
    "compensation": ("00265e5eae1515e79c91c4b38f1e097341b1af2f8bf4008e27770f0a75f1d3fb",
                     "9e6aef51fa4bbb8fb3a98abf1c4b5dacff7ec8fa65b033f234f3b94bfd33ec94",
                     "4f883f2860e7771fc1959cdd3ad35498f829eb4723a36fbaa406f5b628b25dcc"),
    "primary": ("773d399503bf1b1048aec6825872b588c27b08dcba57152a999ad1d069526bac",
                "51c7b9f5ee8f6efcaae68ff2604077e5f9f517704752ebb0a457c7c4b778c963",
                "091d661c906641efdb1bccd624a3817f69d988b625ac6dbbdf0c54f7e2fccccb"),
    "verifier": ("b347f7784d4febc0798c9066441c76eaf332eb7acf82ea238d1d225deccc74c4",
                 "a8f894027480a8aeb9319d46fdcee8f5e8e2d5a461db43b42f962b9b0b03d906",
                 "416afdc229fb879d6d49e9f6c3771c1abf94a1532deb6c7833b2d89dd52e9352"),
}
PACKAGE_SHA256 = {
    f"{PYTHON_PACKAGE}/__init__.py": "1512cd87dd82efc132854a3c586340568a86e05e31ce1b00caa007b8c41a701c",
    f"{PYTHON_PACKAGE}/codec.py": "b154a15569c790a25cc02b75949914d87a54c4771d373ba5b711261abb699b5d",
    f"{PYTHON_PACKAGE}/constants.py": "dbf22ae1819c54b97f0e05d7f527fddb9ab678d1d0862321fb3f30a7f4f7cf44",
    f"{PYTHON_PACKAGE}/fixture.py": "cd2289a9b5a3a47815928bdcbab54dc7e604c5fb6ecf7499fda8729a8f67dd0e",
    f"{PYTHON_PACKAGE}/matrix.py": "3581efc724199813a9be840f9e1db358faa40a0dad4e4abfb90aaf2bb147e036",
    f"{PYTHON_PACKAGE}/relations.py": "5b480919c41b7535b7d11901076e7d5800a6a566dc22bafcbe3e753bde0a7ed4",
    f"{PYTHON_PACKAGE}/request_set.py": "cecdc19cec1fe969b5d0bb317cd0e231fc16493aa9fb70c04cbcd0ba4eac8f19",
    f"{PYTHON_PACKAGE}/shape.py": "cdc6b7e21aa5e76b4d0aca36359d48cf9d7cd40e399b901b9240e2a921740782",
}
PYTHON_SHA256 = {**PACKAGE_SHA256,
    CHECKER: "6de1efdbe21dc0bcbeea399eb4705ccd66a6c2e726b9c5bb2cf89d02a6f7f532",
    PYTHON_TEST: "1ba5a0e3d1265fea745679b5111f5ec91a79f39420b60ffb3984f0f2a125086d"}
CORE_SHA256 = {SEMANTIC_DECISION: SEMANTIC_DECISION_SHA256, SCHEMA: SCHEMA_SHA256,
               GOLDEN: GOLDEN_SHA256, **PYTHON_SHA256}
SCAFFOLD_OWNERS = frozenset((*CORE_SHA256, GOVERNANCE_DECISION,
                             GOVERNANCE_MODULE, GOVERNANCE_TEST))
GO_SHA256 = {
    "action.go": "a03c8a926c2a6940a3ad13a06c12a47da8f32afd42f82225f33dbf7092b995b0",
    "bounds_test.go": "f901013f83633d52eee025733d4579a67c5a98bca5f073a645bdd8fb19f9a47e",
    "budget.go": "faa3b4ac8165ecd097c582daacfaf0ebaac025735256b9a146d02ab91643dd9b",
    "codec.go": "96ce87da78cd6ae042b7290dff3dc6e4e5feb67df8acf54f921164ddb5e6cdd4",
    "constants.go": "fbc7f50443252bd1c5718b063055a8dc04f2ffc0a950f20d5804ef807a5e66a4",
    "contract_test.go": "9eb8b35412f2f917ef86ff9f098d3de19c7569a6a02796c7893d4b567f987703",
    "entry.go": "d6e35f266098bbea214296a89d174d4e07c52e0a2103bcce30bc2088a61974d9",
    "matrix.go": "3078365115c937378c2fc4fbdced30da7543a89660cad5c1af0617df254de1e6",
    "measure.go": "697845cb0b3dcd169dce97c27cafdc713615f27e9f244425ae013e9fe97193ed",
    "model.go": "c0f6e063b1d983e2c1c17b004b7142fea89dd44fa1ccf56210909e0aae0f0725",
    "primitives.go": "a3b7b8b3f251c27a5417e8472ecfee478ccb34cbcfb475e6f90e68f88644e869",
    "public_api_test.go": "c69579de36c166f8f6d5d52b49d1895608662976d42d4eff68a83b898501dd19",
    "relations_test.go": "873991e6e51903492f40ba8527fe05dc99f3798333f911bb0d4ca6ec83cfeae1",
    "set.go": "0291b61e94dff014315ba0f9e484cd5c5060cf9d242af24c78725c6b134a4724",
    "strict_test.go": "635143933d89d941699a3e0829365aae134384ca9f78e5d4fc3bcd45131d44e0",
    "validation.go": "dd23a1b31ce0c51d9c4991941125568f2c9a5e2af653a6be9763f2c3b81ec89c",
}
RUST_SHA256 = {
    "action.rs": "517690ca1739c5ac889437ff815ab2307a6c47506baf604ea01bb1b3f856bea9",
    "matrix.rs": "17aaeb4065735ef075e03d713983d738a6340b34252fad623fc8a2cea62a4c24",
    "mod.rs": "ca933786a207e51026f3b5dea462ae702680a41e9630d1d86edcbb9c80890ec2",
    "model.rs": "f08827fcc84ba59418c9024b50a1ef37778ddb7cc8dee1098c85e6a48da78d3c",
    "profile.rs": "a4da5c66492fb420ee883c2f78a97e2934fe136677e8c93305b066a7f59732f0",
    "relations.rs": "4378c66629279eba286b05fb50ddce0e786e64c7bcdaf29202090dd8df575af3",
    "request_set.rs": "638507f077605a66c4ed39d96b67b6c6161163eb0ba1b0b4821f7810a5ac54ca",
    "tests/contract.rs": "7e153d5106fad215a602bb5448f85760972f266cdb12a6965f6a06f378dc84f3",
    "tests/mod.rs": "aed5055cbd0eb84cc194808480c297698008f4ec5f596ea464ccc7f3a61ece37",
    "tests/relations.rs": "9ea38c2faaccca79ecdcead01038f8de1381e3bce7eeb3adc6a12ed8cbb754f2",
    "tests/strict.rs": "ff33b0bd288bb8844382e40254c4877e7a8dd20cd60cce75db1336e7720f6054",
    "wire.rs": "feaf560bf0856446e506b0e4684214c2772707ae59cf038698ac0e431e19c823",
}

ATTESTATIONS = {name: False for name in ATTESTATION_FIELDS}
COMPLETION = {
    "grant_request_set_structural_repository_slice_complete": True,
    "grant_request_set_complete": False, "proposal_authority_binding_complete": False,
    "policy_evaluation_complete": False, "separation_of_duty_evaluation_complete": False,
    "grant_issuance_receipt_complete": False, "authorization_receipt_complete": False,
    "kernel_signature_complete": False, "authenticated_pdp_complete": False,
    "controller_complete": False, "authority_promotion_complete": False,
}
CONTRACT = {
    "profile_id": "grant_request_set_v1", "decision_status": "proposed",
    "delivery": "source_distributed_python_structural_set_with_catalyst_repository_only_go_and_rust_parity",
    "mode": "exact_caller_supplied_proposal_bound_preissuance_request_set_validation",
    "identity": {"exact_three_entry_set": True, "roles": ["compensation", "primary", "verifier"],
                 "total_caller_declared_relation_matrix": True,
                 "approval_refs": "unresolved_declarations_only"},
    "input_boundary": {"checker_argv": ["python3", CHECKER, "--golden", "."],
        "detector_validates_only_the_pinned_golden": True,
        "explicit_file_mode_is_standalone_not_registry_supplied": True,
        "stdin_repository_discovery_clock_database_network_or_cache": False},
    "implementation": {"python": "source_distributed_strict_pure_contract_with_prior_dependencies",
        "go": "catalyst_repository_only_exact16_cross_language_parity_not_scaffolded",
        "rust": "catalyst_repository_only_exact12_cross_language_parity_not_scaffolded",
        "rust_registration": "unique_module_declaration_not_whole_file_pinned",
        "exact_three_language_golden": True},
    "source_distribution": {"copies_exact_thirteen_file_core_and_three_file_governance": True,
        "reuses_prior_dependencies_without_reownership": True,
        "copies_go_rust_or_runtime_registration": False,
        "installs_skill_route_adapter_service_command_pdp_controller_or_runtime": False,
        "adds_registry_scope_kind_evaluator_producer_projector_or_runtime_profile": False},
    "completion": COMPLETION,
    "effective_semantics": {"authorization_decision": "none",
        "proposal_binding_state": "structurally_bound_unauthenticated",
        "requester_authentication_state": "not_evaluated",
        "grant_authentication_state": "not_evaluated",
        "approval_authentication_state": "not_evaluated",
        "policy_evaluation_state": "not_evaluated", "scope_evaluation_state": "not_evaluated",
        "separation_of_duty_evaluation_state": "not_evaluated",
        "budget_evaluation_state": "not_evaluated", "final_risk_evaluation_state": "not_evaluated",
        "grant_issuance_state": "not_performed", "authorization_receipt_id": None,
        "grant_issuance_receipt_id": None, "kernel_signature": None, "persistence": "none"},
    "positive_result": SUCCESS_MARKER, "attestations": ATTESTATIONS, "persistence": "none",
}
CANONICAL_REFS = {
    "grant_request_set_v1_schema": SCHEMA, "grant_request_set_v1_golden_fixture": GOLDEN,
    "grant_request_set_v1_checker": CHECKER,
    "grant_request_set_v1_semantic_decision": SEMANTIC_DECISION,
    "grant_request_set_v1_governance_decision": GOVERNANCE_DECISION,
}
PINS = {
    "grant_request_set_v1_schema_sha256": SCHEMA_SHA256,
    "grant_request_set_v1_golden_fixture_sha256": GOLDEN_SHA256,
    "grant_request_set_v1_decision_sha256": SEMANTIC_DECISION_SHA256,
    "grant_request_set_v1_set_sha256": SET_SHA256,
    **{f"grant_request_set_v1_{role}_{kind}_sha256": values[index]
       for role, values in ENTRY_SHA256.items()
       for index, kind in enumerate(("request", "transaction", "action"))},
    "grant_request_set_v1_python_package_manifest_sha256": PYTHON_PACKAGE_MANIFEST_SHA256,
    "grant_request_set_v1_python_manifest_sha256": PYTHON_MANIFEST_SHA256,
    "grant_request_set_v1_source_manifest_sha256": CORE_MANIFEST_SHA256,
    "grant_request_set_v1_go_manifest_sha256": GO_MANIFEST_SHA256,
    "grant_request_set_v1_rust_module_manifest_sha256": RUST_MODULE_MANIFEST_SHA256,
}
REFERENCE_IMPLEMENTATIONS = {
    "grant_request_set_v1_python": {"ref": PYTHON_PACKAGE,
        "projection": "source_distributed_strict_pure_structural_set"},
    "grant_request_set_v1_python_checker": {"ref": CHECKER,
        "projection": "source_distributed_pinned_golden_or_explicit_file_checker"},
    "grant_request_set_v1_go": {"ref": GO_PACKAGE,
        "projection": "catalyst_repository_only_exact16_cross_language_parity_not_scaffolded"},
    "grant_request_set_v1_rust": {"ref": RUST_PACKAGE,
        "projection": "catalyst_repository_only_exact12_nested_module_parity_not_scaffolded"},
}
NON_CAPABILITY = (
    "ADR-0136/0137 validate only an exact caller-supplied proposal-bound pre-issuance "
    "GrantRequestSet v1 structural aggregate; Registry v44 keeps all twenty-two attestations "
    "false, marks only the narrow structural repository-slice completion true, keeps the other "
    "ten completion claims false, treats Approval refs as unresolved declarations, "
    "keeps authentication, policy, scope, separation-of-duty, budget and risk not_evaluated, "
    "Grant issuance not_performed, authorization none, receipts and signature null, and "
    "persistence none; the Set is not authentication, authorization, policy or SoD decision, "
    "PDP, Grant issuance, receipt, signature, persistence, runtime or controller, authenticates "
    "no source, principal, requester, subject, issuer, approver or verifier, resolves no Approval, "
    "performs no reservation, CAS, append, transition, execution, effect or outcome, installs no "
    "Skill, route, kind, projector, evaluator, producer, adapter, service, command or authority, "
    "copies no Catalyst Go/Rust parity or registration, and re-owns no prior dependency"
)
DETECTOR_ID = "governance.grant_request_set_v1_candidate"
DETECTOR = {"argv": ["python3", CHECKER, "--golden", "."],
    "adapter": "standalone.grantRequestSetV1PinnedGolden",
    "positive": "test_registry_is_v44_scope_neutral_narrow_repository_slice_candidate",
    "negative": "test_scope_argv_authority_completion_and_distribution_drift_fail_closed"}
RUNTIME_REFERENCE_TOKENS = ("grant_request_set_contract", "grantrequestsetcontract")
RUNTIME_REFERENCE_ALLOWED_COUNTS = {
    **{f"{GO_PACKAGE}/{name}": (0, 2 if name == "public_api_test.go" else 1)
       for name in GO_SHA256},
    **{f"{RUST_PACKAGE}/{name}": (0, count) for name, count in {
        "action.rs": 6, "matrix.rs": 11, "mod.rs": 5, "model.rs": 0,
        "profile.rs": 10, "relations.rs": 23, "request_set.rs": 5,
        "tests/contract.rs": 0, "tests/mod.rs": 0, "tests/relations.rs": 0,
        "tests/strict.rs": 0, "wire.rs": 6,
    }.items()},
    RUST_REGISTRATION: (1, 0), CHECKER: (3, 0), PYTHON_TEST: (8, 1),
    GOVERNANCE_MODULE: (8, 2), GOVERNANCE_TEST: (1, 0),
    "harness/agent_engineering/contract.py": (1, 0),
    "harness/agent_engineering/support.py": (1, 1),
    "harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py": (1, 0),
    "harness/governance_engineering/proposal_bound_grant_request_candidate.py": (6, 2),
    "harness/governance_engineering/test_proposal_bound_grant_request_candidate.py": (1, 1),
    "harness/scaffold/grant-request-set-copy-fragment.mjs": (3, 0),
    "harness/scaffold/grant-request-set-upgrade-verification.mjs": (7, 0),
    "harness/scaffold/grant-request-set-v42-projection.mjs": (5, 5),
    "harness/scaffold/test_grant-request-set-upgrade-verification.mjs": (2, 0),
    "harness/scaffold/upgrade-state.mjs": (3, 0),
    "harness/test_governance_engineering_integration.py": (1, 0),
}


def _mapping(value):
    return value if isinstance(value, dict) else {}


def _repository_flavor(repo_root):
    data, error = load_yaml(repo_root / ".agent/project.yml")
    if error or not isinstance(data, dict): return None
    flavor = data.get("repository_flavor")
    try: state_present = (repo_root / SCAFFOLD_STATE).lstat() is not None
    except FileNotFoundError: state_present = False
    except OSError: return None
    if flavor == CATALYST_REPOSITORY_FLAVOR and not state_present: return flavor
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR and state_present: return flavor
    return None


def repository_flavor_issues(repo_root):
    flavor = _repository_flavor(repo_root)
    if flavor is None: return ["repository flavor requires explicit Catalyst identity or scaffold ledger"]
    if flavor == CATALYST_REPOSITORY_FLAVOR: return []
    try:
        raw = read_regular_file(repo_root / SCAFFOLD_STATE, SCAFFOLD_STATE,
                                16 * 1024 * 1024, (0o600, 0o640, 0o644))
        state = json.loads(raw)
    except (OSError, UnicodeError, ValueError) as error:
        return [f"{SCAFFOLD_STATE}: scaffold repository identity unreadable: {error}"]
    if (not isinstance(state, dict) or set(state) != {"version", "copied"}
            or state.get("version") != 1 or not isinstance(state.get("copied"), list)):
        return [f"{SCAFFOLD_STATE}: scaffold repository identity drifted"]
    copied = state["copied"]
    canonical = lambda value: (isinstance(value, str) and value and "\\" not in value
        and "\0" not in value and not value.startswith("/") and all(part not in ("", ".", "..")
        and ":" not in part and not part.endswith((" ", ".")) for part in value.split("/")))
    if any(not canonical(value) for value in copied) or len(copied) != len(set(copied)):
        return [f"{SCAFFOLD_STATE}: copied paths must be canonical and unique"]
    missing = sorted(SCAFFOLD_OWNERS - set(copied))
    return [f"{SCAFFOLD_STATE}: exact16 scaffold identity missing {', '.join(missing)}"] if missing else []


def registry_issues(data, path):
    issues = []
    if data.get("version") != ACTIVE_REGISTRY_VERSION: issues.append(f"{path}: GrantRequestSet candidate requires Registry v{ACTIVE_REGISTRY_VERSION}")
    if data.get("grant_request_set_v1_candidate_contract") != CONTRACT:
        issues.append(f"{path}: GrantRequestSet candidate contract drifted")
    if data.get("scope") != EXPECTED_SCOPE: issues.append(f"{path}: GrantRequestSet cannot expand Registry scope")
    canonical = json.dumps(data.get("scope"), sort_keys=True, separators=(",", ":")).encode()
    if hashlib.sha256(canonical).hexdigest() != SCOPE_SHA256:
        issues.append(f"{path}: complete scope digest drifted")
    for owner, expected in (("canonical_refs", CANONICAL_REFS), ("contract_pins", PINS),
                            ("reference_implementations", REFERENCE_IMPLEMENTATIONS)):
        actual = _mapping(data.get(owner))
        issues.extend(f"{path}: {owner}.{field} drifted" for field, value in expected.items()
                      if actual.get(field) != value)
        owned = {field for field in actual if isinstance(field, str) and
                 "grantrequestsetv1" in "".join(filter(str.isalnum, field.lower()))}
        if owned != set(expected): issues.append(f"{path}: {owner} GrantRequestSet namespace drifted")
    if NON_CAPABILITY not in (data.get("non_capabilities") or []):
        issues.append(f"{path}: GrantRequestSet non-capability drifted")
    return issues


def core_artifact_issues(repo_root):
    package = repo_root / PYTHON_PACKAGE
    try: info, names = package.lstat(), {entry.name for entry in package.iterdir()}
    except OSError as error: return [f"{PYTHON_PACKAGE}: exact package unreadable: {error}"]
    expected = {path.removeprefix(f"{PYTHON_PACKAGE}/") for path in PACKAGE_SHA256}
    issues = [] if stat.S_ISDIR(info.st_mode) and names == expected else [
        f"{PYTHON_PACKAGE}: exact eight-file package drifted"]
    issues += physical_manifest_issues(repo_root, PACKAGE_SHA256,
        PYTHON_PACKAGE_MANIFEST_SHA256, "GrantRequestSet Python package")
    issues += physical_manifest_issues(repo_root, PYTHON_SHA256,
        PYTHON_MANIFEST_SHA256, "GrantRequestSet Python evidence")
    issues += physical_manifest_issues(repo_root, CORE_SHA256,
        CORE_MANIFEST_SHA256, "GrantRequestSet source core")
    return issues


def golden_issues(repo_root):
    try: request_set = load_golden(repo_root)
    except (OSError, ValueError) as error: return [f"GrantRequestSet exact golden failed: {error}"]
    semantics = CONTRACT["effective_semantics"]
    fields = ("authorization_decision", "proposal_binding_state", "requester_authentication_state",
              "grant_authentication_state", "approval_authentication_state", "policy_evaluation_state",
              "scope_evaluation_state", "separation_of_duty_evaluation_state",
              "budget_evaluation_state", "final_risk_evaluation_state", "grant_issuance_state", "persistence")
    issues = [f"GrantRequestSet {field} drifted" for field in fields
              if request_set.get(field) != semantics[field]]
    if request_set.get("request_set_sha256") != SET_SHA256:
        issues.append("GrantRequestSet identity drifted")
    observed = {}
    for entry in request_set.get("entries", []):
        transaction, request = _mapping(entry.get("transaction")), _mapping(entry.get("proposal_bound_grant_request"))
        role = _mapping(transaction.get("task_binding")).get("role")
        observed[role] = (request.get("request_sha256"), transaction.get("decision_transaction_sha256"),
                          request.get("requested_action_sha256"))
    if observed != ENTRY_SHA256: issues.append("GrantRequestSet entry seals drifted")
    if request_set.get("attestations") != ATTESTATIONS:
        issues.append("GrantRequestSet twenty-two false attestations drifted")
    return issues


def go_parity_issues(repo_root):
    return optional_package_manifest_issues(repo_root, GO_PACKAGE, GO_SHA256,
        GO_MANIFEST_SHA256, "Catalyst GrantRequestSet Go parity", _repository_flavor(repo_root),
        CATALYST_REPOSITORY_FLAVOR, SCAFFOLDED_REPOSITORY_FLAVOR)


def rust_parity_issues(repo_root):
    issues = optional_package_manifest_issues(repo_root, RUST_PACKAGE, RUST_SHA256,
        RUST_MODULE_MANIFEST_SHA256, "Catalyst GrantRequestSet Rust parity",
        _repository_flavor(repo_root), CATALYST_REPOSITORY_FLAVOR, SCAFFOLDED_REPOSITORY_FLAVOR)
    flavor, declaration = _repository_flavor(repo_root), b"pub mod grant_request_set_contract;"
    try: raw = read_regular_file(repo_root / RUST_REGISTRATION, RUST_REGISTRATION)
    except FileNotFoundError: return issues if flavor == SCAFFOLDED_REPOSITORY_FLAVOR else issues + [f"{RUST_REGISTRATION}: registration missing"]
    except (OSError, ValueError) as error: return issues + [f"{RUST_REGISTRATION}: registration unreadable: {error}"]
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR:
        if declaration in raw.splitlines(): issues.append(f"{RUST_REGISTRATION}: scaffold cannot register Catalyst parity")
    elif raw.splitlines().count(declaration) != 1:
        issues.append(f"{RUST_REGISTRATION}: exact unique registration drifted")
    return issues


def runtime_reference_issues(repo_root):
    allowed = RUNTIME_REFERENCE_ALLOWED_COUNTS
    if _repository_flavor(repo_root) == SCAFFOLDED_REPOSITORY_FLAVOR:
        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/", "harness/scaffold/")
        allowed = {path: counts for path, counts in allowed.items()
                   if path != RUST_REGISTRATION and not path.startswith(prefixes)}
    return source_reference_closure_issues(repo_root, RUNTIME_REFERENCE_TOKENS,
                                           allowed, "GrantRequestSet")


def detector_issues(agent_root):
    from engineering_detector_check import detector_index
    detectors, issues = detector_index(agent_root, "engineering/detectors.yml"), []
    item = detectors.get(DETECTOR_ID)
    if not isinstance(item, dict): return ["GrantRequestSet checker-only detector is missing"]
    implementation, invocation, tests = (_mapping(item.get(name)) for name in
                                          ("implementation", "invocation", "tests"))
    if implementation != {"argv": DETECTOR["argv"], "cwd": "repo_root", "shell": False}:
        issues.append("GrantRequestSet pinned-golden detector argv drifted")
    expected = {"owner": "operator", "adapter": DETECTOR["adapter"],
                "acceptance_criterion": None, "load_bearing": False}
    if item.get("state") != "shadow" or invocation != expected:
        issues.append("GrantRequestSet detector must remain operator shadow only")
    for polarity in ("positive", "negative"):
        if _mapping(tests.get(polarity)).get("contains") != DETECTOR[polarity]:
            issues.append(f"GrantRequestSet detector {polarity} sentinel drifted")
    uses = [candidate for candidate in detectors.values() if CHECKER in
            (_mapping(candidate.get("implementation")).get("argv") or [])]
    if uses != [item]: issues.append("GrantRequestSet checker requires exactly one detector")
    return issues


def _skill_inventory_issues(repo_root, agent_root):
    issues = []
    for root, label in ((agent_root / "skills", ".agent/skills"), (repo_root / "skills", "skills")):
        if not root.exists(): continue
        for path in root.rglob("*"):
            if stat.S_ISDIR(path.lstat().st_mode): continue
            relative = f"{label}/{path.relative_to(root).as_posix()}"
            try: raw = read_regular_file(path, relative, 1024 * 1024, (0o600, 0o640, 0o644, 0o664, 0o755))
            except (OSError, ValueError) as error:
                issues.append(f"{relative}: Skill inventory unreadable: {error}"); continue
            text = f"{relative}\n{raw.decode(errors='replace')}".lower()
            normalized = "".join(filter(str.isalnum, text))
            if "grantrequestset" in normalized or any(token.lower() in text for token in
                    (*CANONICAL_REFS.values(), DETECTOR_ID, CHECKER)):
                issues.append(f"{relative}: GrantRequestSet candidate cannot install a Skill")
    return issues


def wiring_issues(agent_root, repo_root=None):
    from agent_engineering.contract import EXTENSION_REFS
    activation, a_error = load_yaml(agent_root / "engineering/activation.yml")
    disciplines, d_error = load_yaml(agent_root / "engineering/disciplines.yml")
    routes, r_error = load_yaml(agent_root / "engineering/context-routes.yml")
    if a_error or d_error or r_error: return ["GrantRequestSet Agent Engineering wiring is unreadable"]
    extensions, issues = _mapping(activation.get("canonical_extension_refs")), []
    issues += [f"GrantRequestSet activation ref {field} drifted" for field, value in CANONICAL_REFS.items()
               if extensions.get(field) != value or EXTENSION_REFS.get(field) != value]
    if extensions != EXTENSION_REFS: issues.append("GrantRequestSet activation projection drifted")
    by_id = {item.get("id"): item for item in disciplines.get("disciplines") or []}
    assets = _mapping(by_id.get("contract")).get("assets") or []
    issues += [f"GrantRequestSet contract asset missing: {value}"
               for value in CANONICAL_REFS.values() if value not in assets]
    projection = {"base_required": _mapping(routes.get("selection")).get("base_required"),
        "routes": [{"id": item.get("id"), "include": item.get("include", [])}
                   for item in routes.get("routes") or [] if isinstance(item, dict)]}
    digest = hashlib.sha256(json.dumps(projection, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    if digest != ROUTE_INCLUSION_SHA256: issues.append("GrantRequestSet context-route inclusion projection drifted")
    encoded = json.dumps(routes, sort_keys=True).lower()
    if (any(token.lower() in encoded for token in (*CANONICAL_REFS.values(), DETECTOR_ID,
            GO_PACKAGE, RUST_PACKAGE, PYTHON_PACKAGE)) or
            "grantrequestset" in "".join(filter(str.isalnum, encoded))):
        issues.append("GrantRequestSet candidate cannot enter a context route")
    if any("grant_request_set" in field and field.endswith("_skill") for field in EXTENSION_REFS):
        issues.append("GrantRequestSet candidate cannot install a Skill")
    return issues + _skill_inventory_issues(repo_root or agent_root.parent, agent_root)


def adr_issues(repo_root):
    issues = proposed_adr_issues(repo_root, SEMANTIC_DECISION, SEMANTIC_DECISION_SHA256,
        SEMANTIC_DECISION_BODY_SHA256, SEMANTIC_DECISION_SELF_SHA256,
        ("unresolved declarations", "not_performed", "twenty-two"), validate_document_bytes)
    return issues + proposed_adr_issues(repo_root, GOVERNANCE_DECISION,
        GOVERNANCE_DECISION_SHA256, GOVERNANCE_DECISION_BODY_SHA256,
        GOVERNANCE_DECISION_SELF_SHA256, ("Registry v43", "exactly sixteen", "initially false"),
        validate_document_bytes)


def roadmap_issues(repo_root):
    if _repository_flavor(repo_root) != CATALYST_REPOSITORY_FLAVOR: return []
    relative = "docs/design/ai-engineering-os/implementation-roadmap.md"
    marker = "GrantRequestSet v1 structural aggregation repository slice"
    try: text = read_regular_file(repo_root / relative, relative).decode()
    except (OSError, ValueError, UnicodeError) as error:
        return [f"{relative}: GrantRequestSet roadmap unreadable: {error}"]
    entries = [line for line in text.splitlines() if marker in line]
    issues = [] if len(entries) == 1 and entries[0].startswith("- [x]") and "DONE" in entries[0] else [
        f"{relative}: GrantRequestSet repository slice must remain one checked DONE item"]
    required = ("完成 Governance Kernel/PDP", "DecisionCapsule 与 AuthorizedTransactionSpec",
                "DecisionTransaction 与有界 rolling controller")
    if any(not any(line.startswith("- [ ]") and token in line for line in text.splitlines())
           for token in required):
        issues.append(f"{relative}: broader proposal/PDP/controller work must remain open")
    return issues


def integration_issues(data, path, repo_root, agent_root):
    return (registry_issues(data, path) + repository_flavor_issues(repo_root)
            + core_artifact_issues(repo_root) + golden_issues(repo_root)
            + go_parity_issues(repo_root) + rust_parity_issues(repo_root)
            + runtime_reference_issues(repo_root) + detector_issues(agent_root)
            + wiring_issues(agent_root, repo_root) + adr_issues(repo_root)
            + roadmap_issues(repo_root))
