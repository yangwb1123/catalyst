"""ADR-0134/0135 proposal-bound GrantRequest candidate governance."""
from __future__ import annotations
import hashlib
import json
import stat
from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from architecture_decision_record_v2 import validate_document_bytes
from engineering_check_support import (
    load_yaml, optional_package_manifest_issues, physical_manifest_issues,
    proposed_adr_issues, read_regular_file, real_directory, source_reference_closure_issues,
)
from proposal_bound_grant_request_contract import load_golden
from proposal_bound_grant_request_contract.constants import ATTESTATION_FIELDS, SUCCESS_MARKER
from .evidence_claim_portable import EXPECTED_SCOPE

SEMANTIC_DECISION = "docs/adr/ADR-0134-proposal-bound-grant-request-structural-binding-v1.md"
GOVERNANCE_DECISION = "docs/adr/ADR-0135-proposal-bound-grant-request-governance-registry-v42.md"
SCHEMA = "docs/contracts/proposal-bound-grant-request-v1.schema.json"
GOLDEN = "docs/contracts/fixtures/proposal-bound-grant-request-v1.json"
PYTHON_PACKAGE = "harness/proposal_bound_grant_request_contract"
CHECKER = "harness/proposal_bound_grant_request_contract_check.py"
PYTHON_TEST = "harness/test_proposal_bound_grant_request_contract.py"
GOVERNANCE_MODULE = "harness/governance_engineering/proposal_bound_grant_request_candidate.py"
GOVERNANCE_TEST = "harness/governance_engineering/test_proposal_bound_grant_request_candidate.py"
GO_PACKAGE = "forge-core/internal/proposalboundgrantrequestcontract"
RUST_PACKAGE = "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract"
RUST_REGISTRATION = "forge-runtime/crates/domain/src/lib.rs"
SCAFFOLD_STATE = ".agent/scaffold-state.json"
CATALYST_REPOSITORY_FLAVOR = "catalyst_source"
SCAFFOLDED_REPOSITORY_FLAVOR = "scaffolded_project"
ROUTE_INCLUSION_SHA256 = "ff3794e9b7f3ce33cdf2a4154caa44ff99b91c0347d069ecb68662d2b1a3a144"
SCOPE_SHA256 = "8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c"
SEMANTIC_DECISION_SHA256 = "f38f9ec663c7e26dffcf0e2c2cb6e54d223904baea570552e81ecef6468a9779"
SEMANTIC_DECISION_BODY_SHA256 = "dd48f95d540f3b99ca0d5aa798f9e2fa804dfba334745a3dffb0848a6da9101e"
SEMANTIC_DECISION_SELF_SHA256 = "1ad1e9ee8830188ce778e9d538721025f62b1a8b4463e734f536d5380fc3b8f2"
GOVERNANCE_DECISION_SHA256 = "caecee69750c38bda2f5ad3281eab1db00698d52309bf23512896f5757de67af"
GOVERNANCE_DECISION_BODY_SHA256 = "308ea4fa0057562ea6c5ae4b48a2e0addd36df46abac36947fb9808743d1f44e"
GOVERNANCE_DECISION_SELF_SHA256 = "fc57b0d12f204679688f391f2bbd52b406808ee99764b6ca9b6de69318b4a115"
SCHEMA_SHA256 = "9b20eb19c96a7eb2024b3d408d216ec13cfcb4cf5546882934891bca87cae449"
GOLDEN_SHA256 = "75c3f28c91ea30d6f988bdc4576dddb3d9a99c42a718f1343fd1075bc8b73074"
REQUEST_SHA256 = "d296fce4a48d648215a24abee45bfb7a04d73f509a0825ff8a9083d7de1278ac"
CLOSURE_SHA256 = "367427204e6198ac9b47900432055d85cfe2b0a9820420f140a88ae3c9d90b14"
GRANT_ENVELOPE_SHA256 = "3b7ecf4c87697400a860a61595e9404fdfa487b61ad1843155b39468615c67f9"
APPROVAL_ENVELOPE_SHA256 = "3e302cddb2bbf27b16a6f7aa26f6bd5579d4e71ddde7aac1afa9b1f2b240e721"
PYTHON_MANIFEST_SHA256 = "d00902cd8893eb4cc76f73ed04089d40842cd6ed0f29a7466c36112da9000e54"
CORE_MANIFEST_SHA256 = "4bb18b8e8fe30a7cd0286f0039bfd3cc89c0a9be6d119e672b32030289101483"
GO_MANIFEST_SHA256 = "c41bb6659136854ca1f2774ddf1f568dbc8f7e4423fa2955876217419c5edf7b"
RUST_MODULE_MANIFEST_SHA256 = "23e23b57a48981e35f75184c4bf12972961afa7be298e06f16fe0741d0487079"

PYTHON_SHA256 = {
    f"{PYTHON_PACKAGE}/__init__.py": "4f931fd421bebb6bb4dbab8b5f7dd88b9463d3fc2faa519de0a5c60c2fdcc9ce",
    f"{PYTHON_PACKAGE}/closure.py": "4738aab3b66e31b97fe92328ed53acf4d01bcbca1c9d0fd74d91b2ac1b230e26",
    f"{PYTHON_PACKAGE}/codec.py": "568ae5bd303e723e98b2ebfdb8cabe5c06acf62d39f76897138e9d650684ab23",
    f"{PYTHON_PACKAGE}/constants.py": "913ae430d73c774158315d99732406ed3b1fecc7789b68af5893c4b11c07da54",
    f"{PYTHON_PACKAGE}/fixture.py": "39e8efc6cc1546268a50a1a2482028c86b1353866525c8fd28316d1af985b254",
    f"{PYTHON_PACKAGE}/relations.py": "3589024a60dceda3c3ebd9fd379b6b74af017adf956d9d59a057051fc3559658",
    f"{PYTHON_PACKAGE}/request.py": "e412345e246d1fc45fa7e982b153374aedb0f42351c28d576d00c0569dbbf7c9",
    f"{PYTHON_PACKAGE}/shape.py": "8a7fd50ee1de913daf652bfd165de572c009241eaf11f6e1502a68f7944f894a",
    CHECKER: "2aaa4ffa0f75881be98bfeaafd01037708026c82ca1d8872637d2a7bccfcae82",
    PYTHON_TEST: "66643f8db29185c20751cc899cc8ced799bab7658e8cd10488f4e47217e01c3a",
}
CORE_SHA256 = {
    SEMANTIC_DECISION: SEMANTIC_DECISION_SHA256, SCHEMA: SCHEMA_SHA256,
    GOLDEN: GOLDEN_SHA256, **PYTHON_SHA256,
}
SCAFFOLD_OWNERS = frozenset((*CORE_SHA256, GOVERNANCE_DECISION, GOVERNANCE_MODULE, GOVERNANCE_TEST))
GO_SHA256 = {
    "closure.go": "1efa3952010583bbbf4e08e7b0bc36f9631ec48ff65f881b82987aa8f02a6aeb",
    "codec.go": "e3e895bee34dad9e8318029841a15b28b7aa2cfb17420b4476f676a40896e220", "constants.go": "de6b6cf40e72dce4779a1ab19995864237126fa1ce8a4981e562e71cf66d45cc",
    "contract_test.go": "909dcbb28b468d445fbdd9ca94ace49c692a3ae5448522460f78ddb914d76b1c", "measure.go": "f231af15d2d06c48f98e586ae6d781813c03cc91b53e27ca30d7f70b5a2422a5",
    "model.go": "04d2aa20b934bb18306528ba10ce3d3850e5296fb1a06aca4220c107f8734d13", "primitives.go": "edae9215c83b9b41de603570cbb87b345d4520988be519f25f5de5cd71f800de",
    "public_api_test.go": "664da4cedebb007fc9ca492a51aecf5cc0877c8d96dea80f1f126363102e6f67", "relations.go": "c6c74dc826f17b4d614656ab46c5bc0ad54d579317c7d84ac8514306e93ea598",
    "relations_test.go": "f46c90889439649149a514c5e65a8c98e8cd1179202fb3685abdc95cf69d7a57", "request.go": "c7b3edb1bdd670a882217bcc879210c75947cf1faa543abd0b134cc85041a97a",
    "request_test.go": "bad829f8f2c19732bd347e18b05d008df2864f8865dd2b5514796dc6be1db935", "request_validation.go": "67dc4e42faac644f2cc3c10e2470c7bddeda40daeab7d2c605dd6935f8e80c6f",
    "scope_primitives.go": "4339cd6525a90e7e35ff5fedb531db1e201ce722beb2f18af57b31c32933a219", "scope_resources.go": "281c6a4a5ad74e4a787750876711ee1a206383061abff743e0e64511fc769010",
    "scope_validation.go": "be4c2d7e28e846412487544734263e6bcc7b241f2e883c297fa0c006435fee0b",
}
RUST_SHA256 = {
    "closure.rs": "9ea9175606b71d7235fceae8d3836a98f198275744c7a499598436be47701da1", "mod.rs": "37455aed7b9346bd98c049e7e93ec66baf3ef427ad77bb1d104a047f5f1cd002",
    "model.rs": "0ba0e7e5b4a8a450616a0974c2b16f45199a7bee25173b9e7764ca0f6738a5e4", "primitives.rs": "202681f3ca15ae7207250e700590c97c6b846e9ac73dca3dd57002d472372526",
    "profile.rs": "381a24ae33c30639568242c71c916c6165388786574c8efd01de82685184f500", "relations.rs": "65158859643d1afaa54416e1c47620dc66001f3469b8579c36e2d47dd2378b62",
    "request.rs": "af13623bfff2fe395bb62b349c02fc628b08f838924095b9203b74bc9ecb1aef", "tests/contract.rs": "210b5a32436146846cdc5dad49d5608046ef1872490e1db8391f431d2b29fd15",
    "tests/mod.rs": "4825ec2dfed8144ad194f654108120c25ba1ea1e5089f8b550f7576a721f8ea5", "tests/relations.rs": "7731445141c92bf603b8024f10f276b645e1df6fc6a5cb5714c596c4461e264d",
    "tests/strict.rs": "e9137bec2f7b35605a7acb5512c076019d58b8f4f6f81521226eb463beaf23c1", "wire.rs": "102050092324618a1dd541fce246ec207b715da4f503b39466e395a3893aa4c6",
}

ATTESTATIONS = {name: False for name in ATTESTATION_FIELDS}
CONTRACT = {
    "profile_id": "proposal_bound_grant_request_v1",
    "decision_status": "proposed",
    "delivery": "source_distributed_python_structural_binding_with_catalyst_repository_only_go_and_rust_parity",
    "mode": "exact_caller_supplied_proposal_bound_grant_request_closure_validation",
    "identity": {"request_and_outer_closure": True,
                 "complete_grant_and_ordered_approval_envelope_digests": True,
                 "structural_binding_without_authority_promotion": True},
    "input_boundary": {
        "checker_argv": ["python3", CHECKER, "--golden", "."],
        "detector_validates_only_the_pinned_golden": True,
        "explicit_file_mode_is_standalone_not_registry_supplied": True,
        "stdin_repository_discovery_clock_database_network_or_cache": False,
    },
    "implementation": {
        "python": "source_distributed_strict_pure_contract_with_prior_dependencies",
        "go": "catalyst_repository_only_cross_language_parity_not_scaffolded",
        "rust": "catalyst_repository_only_cross_language_parity_not_scaffolded",
        "rust_registration": "unique_module_declaration_not_whole_file_pinned",
        "exact_three_language_golden": True,
    },
    "source_distribution": {
        "copies_exact_thirteen_file_core_and_three_file_governance": True,
        "reuses_prior_dependencies_without_reownership": True,
        "copies_go_rust_or_runtime_registration": False,
        "installs_skill_route_adapter_service_product_command_pdp_controller_or_runtime": False,
        "adds_registry_scope_kind_evaluator_producer_projector_or_runtime_profile": False,
    },
    "completion": {
        "proposal_bound_grant_request_structural_repository_slice_complete": True,
        "proposal_authority_binding_complete": False,
        "authorized_transaction_spec_complete": False,
        "authorization_receipt_complete": False,
        "grant_issuance_receipt_complete": False,
        "kernel_signature_complete": False,
        "authenticated_pdp_complete": False,
        "controller_complete": False,
        "authority_promotion_complete": False,
    },
    "effective_semantics": {
        "authorization_decision": "none",
        "proposal_binding_state": "structurally_bound_unauthenticated",
        "requester_authentication_state": "not_evaluated",
        "grant_authentication_state": "not_evaluated",
        "approval_authentication_state": "not_evaluated",
        "authorization_receipt_id": None, "grant_issuance_receipt_id": None,
        "kernel_signature": None, "currentness_state": "not_evaluated",
        "revocation_state": "not_evaluated", "usage_reservation_state": "not_evaluated",
        "persistence": "none",
    },
    "positive_result": SUCCESS_MARKER, "attestations": ATTESTATIONS,
}
CANONICAL_REFS = {
    "proposal_bound_grant_request_v1_schema": SCHEMA,
    "proposal_bound_grant_request_v1_golden_fixture": GOLDEN,
    "proposal_bound_grant_request_v1_checker": CHECKER,
    "proposal_bound_grant_request_v1_semantic_decision": SEMANTIC_DECISION,
    "proposal_bound_grant_request_v1_governance_decision": GOVERNANCE_DECISION,
}
PINS = {
    "proposal_bound_grant_request_v1_schema_sha256": SCHEMA_SHA256,
    "proposal_bound_grant_request_v1_golden_fixture_sha256": GOLDEN_SHA256,
    "proposal_bound_grant_request_v1_decision_sha256": SEMANTIC_DECISION_SHA256,
    "proposal_bound_grant_request_v1_request_sha256": REQUEST_SHA256,
    "proposal_bound_grant_request_v1_closure_sha256": CLOSURE_SHA256,
    "proposal_bound_grant_request_v1_grant_envelope_sha256": GRANT_ENVELOPE_SHA256,
    "proposal_bound_grant_request_v1_approval_envelope_sha256": APPROVAL_ENVELOPE_SHA256,
    "proposal_bound_grant_request_v1_python_manifest_sha256": PYTHON_MANIFEST_SHA256,
    "proposal_bound_grant_request_v1_source_manifest_sha256": CORE_MANIFEST_SHA256,
    "proposal_bound_grant_request_v1_go_manifest_sha256": GO_MANIFEST_SHA256,
    "proposal_bound_grant_request_v1_rust_module_manifest_sha256": RUST_MODULE_MANIFEST_SHA256,
}
REFERENCE_IMPLEMENTATIONS = {
    "proposal_bound_grant_request_v1_python": {
        "ref": PYTHON_PACKAGE, "projection": "source_distributed_strict_pure_structural_binding"},
    "proposal_bound_grant_request_v1_python_checker": {
        "ref": CHECKER, "projection": "source_distributed_pinned_golden_or_explicit_file_checker"},
    "proposal_bound_grant_request_v1_go": {
        "ref": GO_PACKAGE, "projection": "catalyst_repository_only_exact16_cross_language_parity_not_scaffolded"},
    "proposal_bound_grant_request_v1_rust": {
        "ref": RUST_PACKAGE, "projection": "catalyst_repository_only_exact12_nested_module_parity_not_scaffolded"},
}
NON_CAPABILITY = (
    "ADR-0134/0135 only validate an exact caller-supplied ProposalBoundGrantRequest v1 structural binding closure; Registry v44 keeps all twenty-two attestations false, marks only "
    "the narrow structural repository-slice completion true, keeps the other eight completion "
    "claims false, leaves authorization none, authentication/currentness/revocation/usage "
    "not_evaluated, receipts and signature null, and persistence none; it authenticates no "
    "source, principal, Approval, Grant, binding, policy result or verifier, performs no "
    "authorization, receipt issuance, signing, revocation, currentness decision, usage "
    "reservation, CAS, event append, transition, persistence, execution, effect or outcome, "
    "adds no Skill, route, kind, projector, evaluator, producer, adapter, service, command, "
    "runtime, PDP, controller or authority, copies no Catalyst Go/Rust parity or registration, "
    "re-owns no prior dependency, and completes no final proposal authority binding"
)
DETECTOR_ID = "governance.proposal_bound_grant_request_v1_candidate"
DETECTOR = {
    "argv": ["python3", CHECKER, "--golden", "."],
    "adapter": "standalone.proposalBoundGrantRequestV1PinnedGolden",
    "positive": "test_registry_is_v44_scope_neutral_proposal_binding_candidate",
    "negative": "test_scope_argv_authority_completion_and_distribution_drift_fail_closed",
}
RUNTIME_REFERENCE_TOKENS = ("proposal_bound_grant_request_contract", "proposalboundgrantrequestcontract")
RUNTIME_REFERENCE_ALLOWED_COUNTS = {
    **{f"{GO_PACKAGE}/{name}": (0, 2 if name == "public_api_test.go" else 1)
       for name in GO_SHA256},
    **{f"{RUST_PACKAGE}/{name}": (0, count) for name, count in {
        "closure.rs": 8, "mod.rs": 5, "primitives.rs": 15, "profile.rs": 10,
        "relations.rs": 12, "request.rs": 5, "wire.rs": 7,
    }.items()},
    RUST_REGISTRATION: (1, 0), CHECKER: (3, 0), PYTHON_TEST: (5, 1),
    GOVERNANCE_MODULE: (8, 2), GOVERNANCE_TEST: (1, 0),
    "harness/agent_engineering/contract.py": (1, 0),
    "harness/agent_engineering/support.py": (1, 1),
    "harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py": (9, 6),
    "harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py": (1, 1),
    **{f"forge-core/internal/grantrequestsetcontract/{name}": (0, 1) for name in ("action.go", "entry.go", "model.go", "public_api_test.go", "relations_test.go")},
    **{f"forge-runtime/crates/domain/src/grant_request_set_contract/{name}": (1, 0) for name in ("action.rs", "model.rs", "relations.rs", "tests/relations.rs")},
    "harness/grant_request_set_contract/fixture.py": (3, 0), "harness/grant_request_set_contract/relations.py": (2, 0),
    "harness/grant_request_set_contract/shape.py": (1, 0), "harness/test_grant_request_set_contract.py": (2, 0),
    "harness/governance_engineering/grant_request_set_candidate.py": (1, 0),
    "harness/governance_engineering/test_grant_request_set_candidate.py": (1, 0),
    "harness/scaffold/proposal-bound-grant-request-copy-fragment.mjs": (3, 0),
    "harness/scaffold/proposal-bound-grant-request-upgrade-verification.mjs": (7, 0),
    "harness/scaffold/proposal-bound-grant-request-v41-projection.mjs": (5, 5),
    "harness/scaffold/test_proposal-bound-grant-request-upgrade-verification.mjs": (2, 0),
    "harness/scaffold/upgrade-state.mjs": (3, 0),
    "harness/test_governance_engineering_integration.py": (1, 0),
}


def _mapping(value): return value if isinstance(value, dict) else {}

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
    if flavor is None:
        return ["repository flavor requires explicit Catalyst identity or scaffold ledger"]
    if flavor == CATALYST_REPOSITORY_FLAVOR:
        return []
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
    return ([f"{SCAFFOLD_STATE}: exact16 scaffold identity missing {', '.join(missing)}"]
            if missing else [])

def registry_issues(data, path):
    issues = []
    if data.get("version") != ACTIVE_REGISTRY_VERSION:
        issues.append(f"{path}: proposal-bound GrantRequest candidate requires Registry v{ACTIVE_REGISTRY_VERSION}")
    if data.get("proposal_bound_grant_request_v1_candidate_contract") != CONTRACT:
        issues.append(f"{path}: proposal-bound GrantRequest candidate contract drifted")
    if data.get("scope") != EXPECTED_SCOPE:
        issues.append(f"{path}: proposal-bound GrantRequest candidate cannot expand Registry scope")
    canonical = json.dumps(data.get("scope"), sort_keys=True, separators=(",", ":")).encode()
    if hashlib.sha256(canonical).hexdigest() != SCOPE_SHA256:
        issues.append(f"{path}: complete scope digest drifted")
    for owner, expected in (("canonical_refs", CANONICAL_REFS), ("contract_pins", PINS),
                            ("reference_implementations", REFERENCE_IMPLEMENTATIONS)):
        actual = _mapping(data.get(owner))
        issues.extend(f"{path}: {owner}.{field} drifted" for field, value in expected.items()
                      if actual.get(field) != value)
        owned = {field for field in actual if isinstance(field, str) and "proposalboundgrantrequestv1" in "".join(filter(str.isalnum, field.lower()))}
        if owned != set(expected):
            issues.append(f"{path}: {owner} proposal binding namespace drifted")
    if NON_CAPABILITY not in (data.get("non_capabilities") or []):
        issues.append(f"{path}: proposal binding non-capability drifted")
    return issues

def core_artifact_issues(repo_root):
    package = repo_root / PYTHON_PACKAGE
    try:
        info = package.lstat()
        names = {entry.name for entry in package.iterdir()}
    except OSError as error:
        return [f"{PYTHON_PACKAGE}: exact package unreadable: {error}"]
    expected = {path.removeprefix(f"{PYTHON_PACKAGE}/") for path in PYTHON_SHA256
                if path.startswith(f"{PYTHON_PACKAGE}/")}
    issues = [] if stat.S_ISDIR(info.st_mode) and names == expected else [
        f"{PYTHON_PACKAGE}: exact eight-file package drifted"]
    issues.extend(physical_manifest_issues(
        repo_root, PYTHON_SHA256, PYTHON_MANIFEST_SHA256, "proposal binding Python"))
    issues.extend(physical_manifest_issues(
        repo_root, CORE_SHA256, CORE_MANIFEST_SHA256, "proposal binding source core"))
    return issues

def golden_issues(repo_root):
    try:
        closure = load_golden(repo_root)
    except (OSError, ValueError) as error:
        return [f"proposal binding exact golden failed: {error}"]
    request = _mapping(closure.get("proposal_bound_grant_request"))
    semantics = CONTRACT["effective_semantics"]
    expected = {field: semantics[field] for field in (
        "authorization_decision", "proposal_binding_state",
        "requester_authentication_state", "grant_authentication_state",
        "approval_authentication_state")}
    issues = [f"proposal binding {field} drifted" for field, value in expected.items()
              if request.get(field) != value]
    if (request.get("request_sha256") != REQUEST_SHA256
            or closure.get("closure_sha256") != CLOSURE_SHA256
            or closure.get("grant_envelope_sha256") != GRANT_ENVELOPE_SHA256
            or closure.get("approval_envelope_sha256s") != [APPROVAL_ENVELOPE_SHA256]
            or closure.get("result") != SUCCESS_MARKER):
        issues.append("proposal binding semantic seals or result drifted")
    if request.get("attestations") != ATTESTATIONS or closure.get("attestations") != ATTESTATIONS:
        issues.append("proposal binding twenty-two false attestations drifted")
    return issues

def go_parity_issues(repo_root):
    return optional_package_manifest_issues(
        repo_root, GO_PACKAGE, GO_SHA256, GO_MANIFEST_SHA256, "Catalyst Go parity",
        _repository_flavor(repo_root), CATALYST_REPOSITORY_FLAVOR,
        SCAFFOLDED_REPOSITORY_FLAVOR)

def rust_parity_issues(repo_root):
    issues = optional_package_manifest_issues(
        repo_root, RUST_PACKAGE, RUST_SHA256, RUST_MODULE_MANIFEST_SHA256,
        "Catalyst Rust parity", _repository_flavor(repo_root),
        CATALYST_REPOSITORY_FLAVOR, SCAFFOLDED_REPOSITORY_FLAVOR)
    flavor, registration = _repository_flavor(repo_root), repo_root / RUST_REGISTRATION
    declaration = b"pub mod proposal_bound_grant_request_contract;"
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR:
        try:
            raw = read_regular_file(registration, RUST_REGISTRATION)
        except FileNotFoundError:
            return issues
        except (OSError, ValueError) as error:
            return issues + [f"{RUST_REGISTRATION}: registration unreadable: {error}"]
        if declaration in raw.splitlines():
            issues.append(f"{RUST_REGISTRATION}: scaffold cannot register Catalyst parity")
        return issues
    try:
        (repo_root / RUST_PACKAGE).lstat()
        real_directory(repo_root, RUST_REGISTRATION.rsplit("/", 1)[0],
                       "Catalyst Rust registration")
        raw = read_regular_file(registration, RUST_REGISTRATION)
        if raw.splitlines().count(declaration) != 1:
            issues.append(f"{RUST_REGISTRATION}: exact unique registration drifted")
    except (OSError, UnicodeError) as error:
        if flavor == CATALYST_REPOSITORY_FLAVOR:
            issues.append(f"{RUST_REGISTRATION}: registration unreadable: {error}")
    return issues


def runtime_reference_issues(repo_root, *, _admitted_sources=None):
    allowed = RUNTIME_REFERENCE_ALLOWED_COUNTS
    flavor = _repository_flavor(repo_root)
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR:
        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",
                    "forge-core/internal/grantrequestsetcontract/", "forge-runtime/crates/domain/src/grant_request_set_contract/",
                    "harness/scaffold/")
        allowed = {path: counts for path, counts in allowed.items()
                   if path != RUST_REGISTRATION and not path.startswith(prefixes)}
    issues = []
    if _admitted_sources:
        from .transaction_preflight_candidate import _UPSTREAM_REFERENCES
        if (flavor != CATALYST_REPOSITORY_FLAVOR
                or _admitted_sources != _UPSTREAM_REFERENCES[RUNTIME_REFERENCE_TOKENS]
                or not allowed.keys().isdisjoint(_admitted_sources)):
            issues.append("proposal binding: invalid successor source admission")
        else:
            allowed = {**allowed, **_admitted_sources}
    return issues + source_reference_closure_issues(repo_root, RUNTIME_REFERENCE_TOKENS, allowed, "proposal binding")


def detector_issues(agent_root):
    from engineering_detector_check import detector_index
    detectors = detector_index(agent_root, "engineering/detectors.yml")
    item = detectors.get(DETECTOR_ID)
    if not isinstance(item, dict):
        return ["proposal binding checker-only detector is missing"]
    implementation = _mapping(item.get("implementation"))
    invocation, tests, issues = _mapping(item.get("invocation")), _mapping(item.get("tests")), []
    if implementation != {"argv": DETECTOR["argv"], "cwd": "repo_root", "shell": False}:
        issues.append("proposal binding pinned-golden detector argv drifted")
    expected = {"owner": "operator", "adapter": DETECTOR["adapter"],
                "acceptance_criterion": None, "load_bearing": False}
    if item.get("state") != "shadow" or invocation != expected:
        issues.append("proposal binding detector must remain operator shadow only")
    for polarity in ("positive", "negative"):
        if _mapping(tests.get(polarity)).get("contains") != DETECTOR[polarity]:
            issues.append(f"proposal binding detector {polarity} sentinel drifted")
    uses = [candidate for candidate in detectors.values() if CHECKER in
            (_mapping(candidate.get("implementation")).get("argv") or [])]
    if uses != [item]:
        issues.append("proposal binding checker requires exactly one detector")
    return issues


def _skill_inventory_issues(repo_root, agent_root):
    issues = []
    for root, label in ((agent_root / "skills", ".agent/skills"),
                        (repo_root / "skills", "skills")):
        if not root.exists():
            continue
        for path in root.rglob("*"):
            if stat.S_ISDIR(path.lstat().st_mode):
                continue
            relative = f"{label}/{path.relative_to(root).as_posix()}"
            try:
                raw = read_regular_file(path, relative, 1024 * 1024,
                    (0o600, 0o640, 0o644, 0o664, 0o755))
            except (OSError, ValueError) as error:
                issues.append(f"{relative}: Skill inventory unreadable: {error}")
                continue
            text = f"{relative}\n{raw.decode(errors='replace')}".lower()
            named = "proposalboundgrantrequest" in "".join(filter(str.isalnum, text))
            if named or any(token.lower() in text for token in
                            (*CANONICAL_REFS.values(), DETECTOR_ID, CHECKER)):
                issues.append(f"{relative}: proposal binding candidate cannot install a Skill")
    return issues


def wiring_issues(agent_root, repo_root=None):
    from agent_engineering.contract import EXTENSION_REFS
    activation, a_error = load_yaml(agent_root / "engineering/activation.yml")
    disciplines, d_error = load_yaml(agent_root / "engineering/disciplines.yml")
    routes, r_error = load_yaml(agent_root / "engineering/context-routes.yml")
    if a_error or d_error or r_error:
        return ["proposal binding Agent Engineering wiring is unreadable"]
    extensions = _mapping(activation.get("canonical_extension_refs"))
    issues = [f"proposal binding activation ref {field} drifted"
              for field, value in CANONICAL_REFS.items()
              if extensions.get(field) != value or EXTENSION_REFS.get(field) != value]
    if extensions != EXTENSION_REFS:
        issues.append("proposal binding activation projection drifted")
    by_id = {item.get("id"): item for item in disciplines.get("disciplines") or []}
    assets = _mapping(by_id.get("contract")).get("assets") or []
    issues.extend(f"proposal binding contract asset missing: {value}"
                  for value in CANONICAL_REFS.values() if value not in assets)
    projection = {"base_required": _mapping(routes.get("selection")).get("base_required"),
                  "routes": [{"id": item.get("id"), "include": item.get("include", [])}
                             for item in routes.get("routes") or [] if isinstance(item, dict)]}
    digest = hashlib.sha256(json.dumps(
        projection, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    if digest != ROUTE_INCLUSION_SHA256:
        issues.append("proposal binding context-route inclusion projection drifted")
    encoded = json.dumps(routes, sort_keys=True).lower()
    forbidden = (*CANONICAL_REFS.values(), DETECTOR_ID, GO_PACKAGE, RUST_PACKAGE,
                 PYTHON_PACKAGE)
    normalized = "".join(filter(str.isalnum, encoded))
    if any(token.lower() in encoded for token in forbidden) or "proposalboundgrantrequest" in normalized:
        issues.append("proposal binding candidate cannot enter a context route")
    if any("proposal_bound_grant_request" in field and field.endswith("_skill")
           for field in EXTENSION_REFS):
        issues.append("proposal binding candidate cannot install a Skill")
    issues.extend(_skill_inventory_issues(repo_root or agent_root.parent, agent_root))
    return issues

def adr_issues(repo_root):
    issues = proposed_adr_issues(
        repo_root, SEMANTIC_DECISION, SEMANTIC_DECISION_SHA256,
        SEMANTIC_DECISION_BODY_SHA256, SEMANTIC_DECISION_SELF_SHA256,
        ("twenty-two", "structurally_bound_unauthenticated", "opaque"),
        validate_document_bytes)
    issues.extend(proposed_adr_issues(
        repo_root, GOVERNANCE_DECISION, GOVERNANCE_DECISION_SHA256,
        GOVERNANCE_DECISION_BODY_SHA256, GOVERNANCE_DECISION_SELF_SHA256,
        ("Registry v42", "exactly sixteen", "twenty-two"), validate_document_bytes))
    return issues

def roadmap_issues(repo_root):
    if _repository_flavor(repo_root) != CATALYST_REPOSITORY_FLAVOR:
        return []
    relative = "docs/design/ai-engineering-os/implementation-roadmap.md"
    marker = "Proposal-bound GrantRequest structural binding repository slice"
    try:
        text = read_regular_file(repo_root / relative, relative).decode()
    except (OSError, ValueError, UnicodeError) as error:
        return [f"{relative}: proposal binding roadmap unreadable: {error}"]
    entries = [line for line in text.splitlines() if marker in line]
    issues = [] if len(entries) == 1 and entries[0].startswith("- [x]") else [
        f"{relative}: proposal binding repository slice must remain one exact completed item"]
    required = ("完成 Governance Kernel/PDP", "DecisionCapsule 与 AuthorizedTransactionSpec",
                "DecisionTransaction 与有界 rolling controller")
    if any(not any(line.startswith("- [ ]") and token in line for line in text.splitlines())
           for token in required):
        issues.append(f"{relative}: broader proposal/PDP/controller work must remain open")
    return issues


def integration_issues(data, path, repo_root, agent_root, *, _admitted_sources=None):
    return (registry_issues(data, path) + repository_flavor_issues(repo_root)
            + core_artifact_issues(repo_root) + golden_issues(repo_root)
            + go_parity_issues(repo_root) + rust_parity_issues(repo_root)
            + runtime_reference_issues(repo_root, _admitted_sources=_admitted_sources)
            + detector_issues(agent_root)
            + wiring_issues(agent_root, repo_root) + adr_issues(repo_root)
            + roadmap_issues(repo_root))
