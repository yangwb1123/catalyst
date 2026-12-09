"""ADR-0132/0133 unsigned AuthorizedTransactionSpec candidate governance."""
from __future__ import annotations
import hashlib
import json
import stat
from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from architecture_decision_record_v2 import validate_document_bytes
from authorized_transaction_spec_contract import load_golden
from authorized_transaction_spec_contract.constants import ATTESTATION_FIELDS, SUCCESS_MARKER
from engineering_check_support import (
    load_yaml, optional_package_manifest_issues, physical_manifest_issues,
    proposed_adr_issues, read_regular_file, real_directory,
    source_reference_closure_issues,
)
from .evidence_claim_portable import EXPECTED_SCOPE

SEMANTIC_DECISION = "docs/adr/ADR-0132-unsigned-authorized-transaction-spec-structural-projection-v1.md"
GOVERNANCE_DECISION = "docs/adr/ADR-0133-unsigned-authorized-transaction-spec-governance-and-source-distribution.md"
SCHEMA = "docs/contracts/authorized-transaction-spec-unsigned-projection-v1.schema.json"
GOLDEN = "docs/contracts/fixtures/authorized-transaction-spec-unsigned-projection-v1.json"
PYTHON_PACKAGE = "harness/authorized_transaction_spec_contract"
CHECKER = "harness/authorized_transaction_spec_contract_check.py"
PYTHON_TEST = "harness/test_authorized_transaction_spec_contract.py"
GOVERNANCE_MODULE = "harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py"
GOVERNANCE_TEST = "harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py"
GO_PACKAGE = "forge-core/internal/authorizedtransactionspeccontract"
RUST_PACKAGE = "forge-runtime/crates/domain/src/authorized_transaction_spec_contract"
RUST_REGISTRATION = "forge-runtime/crates/domain/src/lib.rs"
SCAFFOLD_STATE = ".agent/scaffold-state.json"
CATALYST_REPOSITORY_FLAVOR = "catalyst_source"
SCAFFOLDED_REPOSITORY_FLAVOR = "scaffolded_project"
ROUTE_INCLUSION_SHA256 = "ff3794e9b7f3ce33cdf2a4154caa44ff99b91c0347d069ecb68662d2b1a3a144"
SCOPE_SHA256 = "8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c"
SEMANTIC_DECISION_SHA256 = "64416d1b1baad7631964b23cbb64efbba682ca5988facda295a04b16e2872308"
SEMANTIC_DECISION_BODY_SHA256 = "6238c06ed6606e49883449b1b82359cdf35fceb7e27cbce560d017e50bb49e6e"
SEMANTIC_DECISION_SELF_SHA256 = "8bda7e90f3f3b453122278570b0a9ff25b87289d76e7c2a79ff1a60795ecdcc6"
GOVERNANCE_DECISION_SHA256 = "5972d96c15481d5c4257cc122fe4d204148dc176d1d97ae3b06d69b462020fbb"
GOVERNANCE_DECISION_BODY_SHA256 = "921a02ac9567d8457e8374da90682bf308f4e0ef033f152938d19a37510339cf"
GOVERNANCE_DECISION_SELF_SHA256 = "ff0a473871cd2b86b4dc80d8f6e36b7a2043cf4badc21c42e52ab0a354752fd2"
SCHEMA_SHA256 = "aa0bd156e5509e1c5d172bd5e675c86dc4ff087a300dc0a2c03785473399d429"
GOLDEN_SHA256 = "c7bf09f50ba8ef07a55dc92d94f794e62ebcda29ca4391e0be81a52a82cfa4e2"
SPEC_SHA256 = "8977b1faecc1f80428ec30ca7e540c2fc11965fa4a486a73fc679412905499ac"
CLOSURE_SHA256 = "526567860a2cf8880c3dfd97e6f1c0b38e952b0ddd9dd9e6831f6f8d24cc4f49"
PYTHON_MANIFEST_SHA256 = "394128561fb1c32dbc9558840056619e54b7d1d2da8d9a419eea28cc8958be01"
CORE_MANIFEST_SHA256 = "87c5851d052e78e40e7a1c26772389e4ebd67b8c6ecbdc7d706b9b9633e6e9e8"
GO_MANIFEST_SHA256 = "a2d6d92b43e1d538499b12d4973c13fdbf902b6f0e1aa30aa9362dfa6b5b41ec"
RUST_MODULE_MANIFEST_SHA256 = "b6df1340d44f47ce77b1e4a03c67fd481678ce61abd625fdbcbc5f0415bcc16d"
PYTHON_SHA256 = {
    f"{PYTHON_PACKAGE}/__init__.py": "6213247abe193c018369dad0e73a293bfc5557bf3d24fd929122ba6863827291",
    f"{PYTHON_PACKAGE}/closure.py": "f31b339b915043d4e559b08614452aa9b7f1dadc23c510947a4e68b6028b6627",
    f"{PYTHON_PACKAGE}/codec.py": "1879500379b5e186882146907b6bb76f4a64bca4b52773a150b47c7a5659b325",
    f"{PYTHON_PACKAGE}/constants.py": "4dd43a0e12ca0f8e9a1b80f6dff44b28ec049ac52a843587c5b087764b882082",
    f"{PYTHON_PACKAGE}/fixture.py": "9bf377434e65a85bb5e4c5b127fc71e3d3a0bdbcdcfb7f931c8d02c7f9f1503b",
    f"{PYTHON_PACKAGE}/projection.py": "7c2dc27ebb1b8c650c1d4bf472fcfa5b327e40edcbd7bfe531e91bcac9a6740f",
    f"{PYTHON_PACKAGE}/relations.py": "74493c60f132bf9076dd14af971d8a872c982e87dd868b00b20db498b6483c94",
    f"{PYTHON_PACKAGE}/shape.py": "130760f7b44d0c06784d9a2f7109ea0a0e3e8e905cfaad3b4a1d03da27afaa08",
    CHECKER: "989ae8499c7d4dadb3d9250eb1887dc51329c2d6f72ec19cda4e9b98dc7ea816",
    PYTHON_TEST: "6c7c75391c4c241a3e608a4568bdeefec01b8029c16bfcd89761212e1224429b",
}
CORE_SHA256 = {SEMANTIC_DECISION: SEMANTIC_DECISION_SHA256, SCHEMA: SCHEMA_SHA256,
               GOLDEN: GOLDEN_SHA256, **PYTHON_SHA256}
SCAFFOLD_OWNERS = frozenset((*CORE_SHA256, GOVERNANCE_DECISION,
                             GOVERNANCE_MODULE, GOVERNANCE_TEST))
GO_SHA256 = {
    "closure.go": "e966ddef4dfd735eec0dde7ac95c94fe1c9f83bf9b0eb7dd7ff54e9cbd943296", "codec.go": "702c8ca8893c6b2282013b0f597eeadd587dffb901cd9510ca14c01c2d9f42a6",
    "constants.go": "cf2c797960bf8666cc5d1b737ca3756ceb442b891d662e0340e3a09450c19142", "contract_test.go": "ab154c0ff760ab4b96282be357c29f710c3165f2454402f33083dbcf3c3ed38a",
    "inputs.go": "b2edabb44f74fd2df3bc4d93cf87b1fd4559e106344dd25b5a326c6fbe398a7a", "measure.go": "d990cdc2d2f60220a78bae58e8b881002e8bbbf43e62b484dbd3d0d3089d7f5a",
    "model.go": "05482552a526f7d3282819e7fea206d047df2edfcf4ed458e132dfe0abf3ddf6", "projection.go": "6190930a481aa470d8483e33ddfc78e397684294133b1eab64579483c3a03a8e",
    "public_api_test.go": "9aa1a2b664b4b80f1399649cce3354bedcae1afcba0abd71e8ce410de2b404b6", "relations.go": "7372c865f9fbf98aee74355e6d304fd628bef1b6ed1a2884c7f4511be1a8d796",
    "relations_test.go": "ebf5f85422f4c034ede2086ae18bdabb00a91b45d5a9d223ce3cb293afc12bb9", "scope.go": "d6324eef135c38a727a0732ecb7e731e641f746d7417f06cebc23661f874ea1d",
    "shape.go": "7a58f9d83fcd3f1917af85e1f026fb723404fb57cf64666a21e74979ee3d5b96", "strict_test.go": "648326a44ca157277c439fb86f546f0665071fa5a0a86144e7660d823f640754",
}
RUST_SHA256 = {
    "closure.rs": "5ea0fac7aa2229cb2691a99b783285ae7693aea66ef06f8513ee19e50784d27b", "mod.rs": "7487736fc81fe27669e57648a8326f0f1ba32b6206b48b56701daca5c179f538",
    "model.rs": "4fdd9081a46a9ffff07d1826a5f61f5df47743f058f02e543732b5d88bfb506f", "primitives.rs": "b9ce86b2fa7f8953d94552c99214da4f6e5a851e82980bab3e3160fb1746dede",
    "profile.rs": "2d0e42f804e53bbe6c695119761928a064587f761425e8ab5b7684c2ba48d26e", "projection.rs": "990bdfb1b75b6c238d6cf44a117e17c5df76caffdabe790a462d9f659ed0be54",
    "relations.rs": "7880f61bd66956cd654c7255f686e70b484fd27595dbbf42a943f133b21882da", "tests/boundary.rs": "10f847ff085dec6128f926386064883c57fdcc1c5a8c9150768b27dc69b6dc25",
    "tests/contract.rs": "7db8f658196e79b1ee6c4fb99553ce0dc5292045ff63dfeb29d7b2121d4900fe", "tests/mod.rs": "d4e124927eccd877221523aa6e4988e5a3174d3f2fae0fa5e2c897eda10f2cce",
    "tests/relations.rs": "64fa22073e8963322de688c66450a81764d38b08935c20574fcfcb1c3531d8e0", "tests/strict.rs": "a5cd0f9e9e51cb6d9b0ad6beb69048629af1bc4bcb7d45a7222b0b0b3bfdd36f",
    "wire.rs": "3523a6b7e9d02e9f89f2b1b7a03c289a27c07102a05b51860f394e9307129fca",
}
ATTESTATIONS = {name: False for name in ATTESTATION_FIELDS}
CONTRACT = {
    "profile_id": "authorized_transaction_spec_unsigned_projection_v1",
    "decision_status": "proposed",
    "delivery": "source_distributed_python_structural_projection_with_catalyst_repository_only_go_and_rust_parity",
    "mode": "exact_caller_supplied_unsigned_authorized_transaction_spec_projection_closure_validation",
    "identity": {"two_object_projection_closure": True,
                 "exact_upstream_record_embedding": True,
                 "projection_specific_domain_seals": True},
    "input_boundary": {
        "checker_argv": ["python3", CHECKER, "--golden", "."],
        "detector_validates_only_the_pinned_golden": True,
        "explicit_file_mode_is_standalone_not_registry_supplied": True,
        "stdin_repository_discovery_clock_database_network_or_cache": False,
    },
    "implementation": {
        "python": "source_distributed_strict_pure_contract_with_existing_prior_dependencies",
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
        "unsigned_authorized_transaction_spec_structural_projection_repository_slice_complete": True,
        "authorized_transaction_spec_complete": False,
        "proposal_authority_binding_complete": False,
        "authorization_receipt_complete": False,
        "grant_issuance_receipt_complete": False,
        "kernel_signature_complete": False,
        "authenticated_pdp_complete": False,
        "controller_complete": False,
        "authority_promotion_complete": False,
    },
    "effective_semantics": {
        "authorization_decision": "none",
        "proposal_authority_binding_state": "unavailable_in_upstream_v1",
        "approval_policy_state": "not_evaluated",
        "authorization_receipt_id": None,
        "grant_issuance_receipt_id": None,
        "kernel_signature": None,
        "required_threshold": None,
        "separation_of_duties_proof": None,
        "required_compensation_supported": False,
    },
    "positive_result": SUCCESS_MARKER,
    "attestations": ATTESTATIONS,
    "persistence": "none",
}
CANONICAL_REFS = {
    "authorized_transaction_spec_unsigned_projection_v1_schema": SCHEMA,
    "authorized_transaction_spec_unsigned_projection_v1_golden_fixture": GOLDEN,
    "authorized_transaction_spec_unsigned_projection_v1_checker": CHECKER,
    "authorized_transaction_spec_unsigned_projection_v1_semantic_decision": SEMANTIC_DECISION,
    "authorized_transaction_spec_unsigned_projection_v1_governance_decision": GOVERNANCE_DECISION,
}
PINS = {
    "authorized_transaction_spec_unsigned_projection_v1_schema_sha256": SCHEMA_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_golden_fixture_sha256": GOLDEN_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_decision_sha256": SEMANTIC_DECISION_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_spec_sha256": SPEC_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_closure_sha256": CLOSURE_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_python_manifest_sha256": PYTHON_MANIFEST_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_source_manifest_sha256": CORE_MANIFEST_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_go_manifest_sha256": GO_MANIFEST_SHA256,
    "authorized_transaction_spec_unsigned_projection_v1_rust_module_manifest_sha256": RUST_MODULE_MANIFEST_SHA256,
}
REFERENCE_IMPLEMENTATIONS = {
    "authorized_transaction_spec_unsigned_projection_v1_python": {
        "ref": PYTHON_PACKAGE, "projection": "source_distributed_strict_pure_contract_with_prior_dependencies"},
    "authorized_transaction_spec_unsigned_projection_v1_python_checker": {
        "ref": CHECKER, "projection": "source_distributed_pinned_golden_or_explicit_file_checker"},
    "authorized_transaction_spec_unsigned_projection_v1_go": {
        "ref": GO_PACKAGE, "projection": "catalyst_repository_only_exact14_cross_language_parity_not_scaffolded"},
    "authorized_transaction_spec_unsigned_projection_v1_rust": {
        "ref": RUST_PACKAGE, "projection": "catalyst_repository_only_exact13_nested_module_parity_with_unpinned_unique_registration_not_scaffolded"},
}
NON_CAPABILITY = (
    "ADR-0132/0133 only validate an exact caller-supplied unsigned AuthorizedTransactionSpec "
    "structural projection closure; Registry v44 keeps all twenty-two attestations false, marks "
    "only the narrow unsigned structural projection repository slice completion true, keeps the "
    "remaining eight completion claims false, authorization none, receipts and signature null, "
    "proposal binding unavailable, approval policy not_evaluated and persistence none, authenticates no source, "
    "principal, Approval, Grant, binding, policy result or verifier, performs no authorization, "
    "usage reservation, CAS, event append, transition, persistence, execution, effect, outcome "
    "or broader capability completion, adds no Skill, route, kind, projector, evaluator, producer, adapter, service, "
    "product command, runtime profile, PDP, controller or authority, copies no Catalyst Go or "
    "Rust parity or registration, re-owns no prior dependency, and does not complete the final "
    "AuthorizedTransactionSpec, proposal binding, receipts, signature, authenticated PDP, "
    "controller or authority promotion"
)
DETECTOR_ID = "governance.authorized_transaction_spec_unsigned_projection_v1_candidate"
DETECTOR = {
    "argv": ["python3", CHECKER, "--golden", "."],
    "adapter": "standalone.authorizedTransactionSpecUnsignedProjectionV1PinnedGolden",
    "positive": "test_registry_is_v44_scope_neutral_unsigned_projection_candidate",
    "negative": "test_scope_argv_authority_completion_and_distribution_drift_fail_closed",
}
RUNTIME_REFERENCE_TOKENS = ("authorized_transaction_spec_contract", "authorizedtransactionspeccontract")
RUNTIME_REFERENCE_ALLOWED_COUNTS = {
    **{f"{GO_PACKAGE}/{name}": (0, count) for name, count in {
        "closure.go": 1, "codec.go": 1, "constants.go": 1,
        "contract_test.go": 1, "inputs.go": 1, "measure.go": 1,
        "model.go": 1, "projection.go": 1, "public_api_test.go": 2,
        "relations.go": 1, "relations_test.go": 1, "scope.go": 1,
        "shape.go": 1, "strict_test.go": 1,
    }.items()},
    **{f"{RUST_PACKAGE}/{name}": (0, count) for name, count in {
        "closure.rs": 8, "mod.rs": 5, "primitives.rs": 8,
        "profile.rs": 8, "projection.rs": 10, "relations.rs": 8,
        "tests/contract.rs": 4, "tests/relations.rs": 1, "wire.rs": 7,
    }.items()},
    RUST_REGISTRATION: (1, 0), CHECKER: (4, 0), PYTHON_TEST: (5, 0),
    GOVERNANCE_MODULE: (9, 2), GOVERNANCE_TEST: (1, 0),
    "harness/agent_engineering/contract.py": (1, 0),
    "harness/agent_engineering/support.py": (1, 1),
    "harness/scaffold/authorized-transaction-spec-unsigned-projection-copy-fragment.mjs": (3, 0),
    "harness/scaffold/authorized-transaction-spec-unsigned-projection-upgrade-verification.mjs": (7, 0),
    "harness/scaffold/authorized-transaction-spec-unsigned-projection-v40-projection.mjs": (4, 2),
    "harness/scaffold/test_authorized-transaction-spec-unsigned-projection-upgrade-verification.mjs": (2, 0),
    "harness/scaffold/upgrade-state.mjs": (3, 0),
    "harness/test_governance_engineering_integration.py": (1, 0),
    "forge-core/internal/proposalboundgrantrequestcontract/closure.go": (0, 1),
    "forge-core/internal/proposalboundgrantrequestcontract/model.go": (0, 1),
    "forge-core/internal/proposalboundgrantrequestcontract/public_api_test.go": (0, 1),
    "forge-core/internal/proposalboundgrantrequestcontract/relations.go": (0, 1),
    "forge-core/internal/proposalboundgrantrequestcontract/relations_test.go": (0, 1),
    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/closure.rs": (1, 0),
    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/model.rs": (1, 0),
    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/relations.rs": (1, 0),
    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/tests/relations.rs": (1, 0),
    "harness/governance_engineering/test_proposal_bound_grant_request_candidate.py": (1, 0),
    "harness/proposal_bound_grant_request_contract/codec.py": (1, 0),
    "harness/proposal_bound_grant_request_contract/fixture.py": (1, 0),
    "harness/proposal_bound_grant_request_contract/relations.py": (2, 0),
    "harness/test_proposal_bound_grant_request_contract.py": (1, 0),
    "harness/grant_request_set_contract/codec.py": (1, 0),
}

def _mapping(value): return value if isinstance(value, dict) else {}

def _repository_flavor(repo_root):
    data, error = load_yaml(repo_root / ".agent/project.yml")
    if error or not isinstance(data, dict): return None
    flavor = data.get("repository_flavor")
    try: (repo_root / SCAFFOLD_STATE).lstat(); state_present = True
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
    canonical = lambda value: (isinstance(value, str) and value and "\\" not in value and
        "\0" not in value and not value.startswith("/") and all(part not in ("", ".", "..")
        and ":" not in part and not part.endswith((" ", ".")) for part in value.split("/")))
    if any(not canonical(value) for value in copied) or len(copied) != len(set(copied)):
        return [f"{SCAFFOLD_STATE}: copied paths must be canonical and unique"]
    missing = sorted(SCAFFOLD_OWNERS - set(copied))
    return ([f"{SCAFFOLD_STATE}: exact16 scaffold identity missing {', '.join(missing)}"]
            if missing else [])

def registry_issues(data, path):
    issues = []
    if data.get("version") != ACTIVE_REGISTRY_VERSION: issues.append(f"{path}: unsigned ATS candidate requires Registry v{ACTIVE_REGISTRY_VERSION}")
    if data.get("authorized_transaction_spec_unsigned_projection_v1_candidate_contract") != CONTRACT:
        issues.append(f"{path}: unsigned ATS candidate contract drifted")
    if data.get("scope") != EXPECTED_SCOPE: issues.append(f"{path}: unsigned ATS candidate cannot expand Registry scope")
    canonical = json.dumps(data.get("scope"), sort_keys=True, separators=(",", ":")).encode()
    if hashlib.sha256(canonical).hexdigest() != SCOPE_SHA256: issues.append(f"{path}: complete scope digest drifted")
    for owner, expected in (("canonical_refs", CANONICAL_REFS), ("contract_pins", PINS),
                            ("reference_implementations", REFERENCE_IMPLEMENTATIONS)):
        actual = _mapping(data.get(owner))
        issues.extend(f"{path}: {owner}.{field} drifted" for field, value in expected.items()
                      if actual.get(field) != value)
    if NON_CAPABILITY not in (data.get("non_capabilities") or []):
        issues.append(f"{path}: unsigned ATS non-capability drifted")
    return issues

def core_artifact_issues(repo_root):
    package = repo_root / PYTHON_PACKAGE
    try:
        info = package.lstat()
        names = {entry.name for entry in package.iterdir()}
    except OSError as error: return [f"{PYTHON_PACKAGE}: exact package unreadable: {error}"]
    expected = {path.removeprefix(f"{PYTHON_PACKAGE}/") for path in PYTHON_SHA256
                if path.startswith(f"{PYTHON_PACKAGE}/")}
    issues = [] if stat.S_ISDIR(info.st_mode) and names == expected else [f"{PYTHON_PACKAGE}: exact eight-file package drifted"]
    issues.extend(physical_manifest_issues(repo_root, PYTHON_SHA256, PYTHON_MANIFEST_SHA256,
                                           "unsigned ATS Python"))
    issues.extend(physical_manifest_issues(repo_root, CORE_SHA256, CORE_MANIFEST_SHA256,
                                           "unsigned ATS source core"))
    return issues

def golden_issues(repo_root):
    try: closure = load_golden(repo_root)
    except (OSError, ValueError) as error: return [f"unsigned ATS exact golden failed: {error}"]
    spec = _mapping(closure.get("unsigned_spec")); semantics = CONTRACT["effective_semantics"]
    expected = {"authorization_decision": semantics["authorization_decision"],
                "proposal_authority_binding_state": semantics["proposal_authority_binding_state"],
                "authorization_receipt_id": None, "grant_issuance_receipt_id": None,
                "kernel_signature": None}
    issues = [f"unsigned ATS {field} drifted" for field, value in expected.items()
              if spec.get(field) != value]
    if (spec.get("spec_sha256") != SPEC_SHA256 or closure.get("closure_sha256") != CLOSURE_SHA256
            or closure.get("result") != SUCCESS_MARKER): issues.append("unsigned ATS semantic seal or result drifted")
    if (spec.get("attestations") != ATTESTATIONS or closure.get("attestations") != ATTESTATIONS
            or _mapping(spec.get("approval_policy")).get("policy_state") != "not_evaluated"):
        issues.append("unsigned ATS twenty-two false attestations or policy state drifted")
    return issues

def go_parity_issues(repo_root):
    return optional_package_manifest_issues(repo_root, GO_PACKAGE, GO_SHA256,
        GO_MANIFEST_SHA256, "Catalyst Go parity", _repository_flavor(repo_root),
        CATALYST_REPOSITORY_FLAVOR, SCAFFOLDED_REPOSITORY_FLAVOR)

def rust_parity_issues(repo_root):
    issues = optional_package_manifest_issues(repo_root, RUST_PACKAGE, RUST_SHA256,
        RUST_MODULE_MANIFEST_SHA256, "Catalyst Rust parity", _repository_flavor(repo_root),
        CATALYST_REPOSITORY_FLAVOR, SCAFFOLDED_REPOSITORY_FLAVOR)
    flavor, registration = _repository_flavor(repo_root), repo_root / RUST_REGISTRATION
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR:
        try: raw = read_regular_file(registration, RUST_REGISTRATION)
        except FileNotFoundError: return issues
        except (OSError, ValueError) as error: return issues + [f"{RUST_REGISTRATION}: registration unreadable: {error}"]
        if b"pub mod authorized_transaction_spec_contract;" in raw.splitlines():
            issues.append(f"{RUST_REGISTRATION}: scaffold cannot register Catalyst parity")
        return issues
    try:
        (repo_root / RUST_PACKAGE).lstat()
        real_directory(repo_root, RUST_REGISTRATION.rsplit("/", 1)[0], "Catalyst Rust registration")
        raw = read_regular_file(registration, RUST_REGISTRATION)
        if raw.decode().splitlines().count("pub mod authorized_transaction_spec_contract;") != 1:
            issues.append(f"{RUST_REGISTRATION}: exact unique registration drifted")
    except (OSError, UnicodeError) as error:
        if flavor == CATALYST_REPOSITORY_FLAVOR: issues.append(f"{RUST_REGISTRATION}: registration unreadable: {error}")
    return issues

def runtime_reference_issues(repo_root, *, _admitted_sources=None):
    allowed = RUNTIME_REFERENCE_ALLOWED_COUNTS
    flavor = _repository_flavor(repo_root)
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR:
        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",
                    "forge-core/internal/proposalboundgrantrequestcontract/",
                    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/",
                    "harness/scaffold/")
        allowed = {path: counts for path, counts in allowed.items()
                   if path != RUST_REGISTRATION and not path.startswith(prefixes)}
    issues = []
    if _admitted_sources:
        from .transaction_preflight_candidate import _UPSTREAM_REFERENCES
        if (flavor != CATALYST_REPOSITORY_FLAVOR
                or _admitted_sources != _UPSTREAM_REFERENCES[RUNTIME_REFERENCE_TOKENS]
                or not allowed.keys().isdisjoint(_admitted_sources)):
            issues.append("unsigned ATS: invalid successor source admission")
        else:
            allowed = {**allowed, **_admitted_sources}
    return issues + source_reference_closure_issues(repo_root, RUNTIME_REFERENCE_TOKENS,
                                                    allowed, "unsigned ATS")

def detector_issues(agent_root):
    from engineering_detector_check import detector_index
    detectors = detector_index(agent_root, "engineering/detectors.yml")
    item = detectors.get(DETECTOR_ID)
    if not isinstance(item, dict): return ["unsigned ATS checker-only detector is missing"]
    implementation = _mapping(item.get("implementation")); invocation = _mapping(item.get("invocation"))
    tests = _mapping(item.get("tests")); issues = []
    if implementation != {"argv": DETECTOR["argv"], "cwd": "repo_root", "shell": False}:
        issues.append("unsigned ATS pinned-golden detector argv drifted")
    expected = {"owner": "operator", "adapter": DETECTOR["adapter"],
                "acceptance_criterion": None, "load_bearing": False}
    if item.get("state") != "shadow" or invocation != expected:
        issues.append("unsigned ATS detector must remain operator shadow only")
    for polarity in ("positive", "negative"):
        if _mapping(tests.get(polarity)).get("contains") != DETECTOR[polarity]:
            issues.append(f"unsigned ATS detector {polarity} sentinel drifted")
    uses = [candidate for candidate in detectors.values() if CHECKER in
            (_mapping(candidate.get("implementation")).get("argv") or [])]
    if uses != [item]: issues.append("unsigned ATS checker requires exactly one detector")
    return issues

def _skill_inventory_issues(repo_root, agent_root):
    issues = []
    for root, label in ((agent_root / "skills", ".agent/skills"), (repo_root / "skills", "skills")):
        if not root.exists(): continue
        for path in root.rglob("*"):
            if stat.S_ISDIR(path.lstat().st_mode): continue
            relative = f"{label}/{path.relative_to(root).as_posix()}"
            try: raw = read_regular_file(path, relative, 1024 * 1024, (0o600, 0o640, 0o644, 0o664, 0o755))
            except (OSError, ValueError) as error: issues.append(f"{relative}: Skill inventory unreadable: {error}"); continue
            text = f"{relative}\n{raw.decode(errors='replace')}".lower()
            normalized = "_".join("".join(c if c.isalnum() else " " for c in text).split())
            tokens = set(normalized.split("_"))
            ats_name = ("authorizedtransactionspec" in tokens or "ats" in tokens or
                        {"authorized", "transaction", "spec"}.issubset(tokens))
            named_candidate = {"unsigned", "projection"}.issubset(tokens) and ats_name
            if named_candidate or any(token.lower() in text for token in
                                      (*CANONICAL_REFS.values(), DETECTOR_ID, CHECKER)):
                issues.append(f"{relative}: unsigned ATS candidate cannot install a Skill")
    return issues

def wiring_issues(agent_root, repo_root=None):
    from agent_engineering.contract import EXTENSION_REFS
    activation, a_error = load_yaml(agent_root / "engineering/activation.yml")
    disciplines, d_error = load_yaml(agent_root / "engineering/disciplines.yml")
    routes, r_error = load_yaml(agent_root / "engineering/context-routes.yml")
    if a_error or d_error or r_error: return ["unsigned ATS Agent Engineering wiring is unreadable"]
    extensions = _mapping(activation.get("canonical_extension_refs")); issues = []
    issues.extend(f"unsigned ATS activation ref {field} drifted" for field, value in CANONICAL_REFS.items()
                  if extensions.get(field) != value or EXTENSION_REFS.get(field) != value)
    if extensions != EXTENSION_REFS: issues.append("unsigned ATS activation projection drifted")
    by_id = {item.get("id"): item for item in disciplines.get("disciplines") or []}
    assets = _mapping(by_id.get("contract")).get("assets") or []
    issues.extend(f"unsigned ATS contract asset missing: {value}" for value in CANONICAL_REFS.values()
                  if value not in assets)
    projection = {"base_required": _mapping(routes.get("selection")).get("base_required"),
                  "routes": [{"id": item.get("id"), "include": item.get("include", [])}
                             for item in routes.get("routes") or [] if isinstance(item, dict)]}
    digest = hashlib.sha256(json.dumps(projection, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    if digest != ROUTE_INCLUSION_SHA256: issues.append("unsigned ATS context-route inclusion projection drifted")
    encoded = json.dumps(routes, sort_keys=True)
    forbidden = (*CANONICAL_REFS.values(), DETECTOR_ID, GO_PACKAGE, RUST_PACKAGE,
                 PYTHON_PACKAGE, "authorizedTransactionSpecUnsignedProjection")
    if any(token in encoded for token in forbidden): issues.append("unsigned ATS candidate cannot enter a context route")
    if any("authorized_transaction_spec_unsigned_projection" in field and field.endswith("_skill")
           for field in EXTENSION_REFS): issues.append("unsigned ATS candidate cannot install a Skill")
    issues.extend(_skill_inventory_issues(repo_root or agent_root.parent, agent_root))
    return issues

def adr_issues(repo_root):
    issues = proposed_adr_issues(repo_root, SEMANTIC_DECISION, SEMANTIC_DECISION_SHA256,
        SEMANTIC_DECISION_BODY_SHA256, SEMANTIC_DECISION_SELF_SHA256,
        ("twenty-two", "unavailable_in_upstream_v1", "Required compensation"), validate_document_bytes)
    issues.extend(proposed_adr_issues(repo_root, GOVERNANCE_DECISION, GOVERNANCE_DECISION_SHA256,
        GOVERNANCE_DECISION_BODY_SHA256, GOVERNANCE_DECISION_SELF_SHA256,
        ("Registry v41", "exactly sixteen files", "twenty-two"), validate_document_bytes))
    return issues

def roadmap_issues(repo_root):
    if _repository_flavor(repo_root) != CATALYST_REPOSITORY_FLAVOR: return []
    relative = "docs/design/ai-engineering-os/implementation-roadmap.md"
    marker = "Unsigned AuthorizedTransactionSpec structural projection repository slice"
    try: text = read_regular_file(repo_root / relative, relative).decode()
    except (OSError, ValueError, UnicodeError) as error: return [f"{relative}: unsigned ATS roadmap unreadable: {error}"]
    entries = [line for line in text.splitlines() if marker in line]
    issues = [] if len(entries) == 1 and entries[0].startswith("- [x]") else [f"{relative}: unsigned ATS repository slice must remain one exact completed item"]
    required = ("完成 Governance Kernel/PDP", "DecisionCapsule 与 AuthorizedTransactionSpec",
                "DecisionTransaction 与有界 rolling controller")
    if any(not any(line.startswith("- [ ]") and token in line for line in text.splitlines())
           for token in required): issues.append(f"{relative}: broader AuthorizedSpec/PDP/controller work must remain open")
    return issues

def integration_issues(data, path, repo_root, agent_root, *, _admitted_sources=None):
    return (registry_issues(data, path) + repository_flavor_issues(repo_root) +
            core_artifact_issues(repo_root) + golden_issues(repo_root) +
            go_parity_issues(repo_root) + rust_parity_issues(repo_root) +
            runtime_reference_issues(repo_root, _admitted_sources=_admitted_sources)
            + detector_issues(agent_root) +
            wiring_issues(agent_root, repo_root) + adr_issues(repo_root) +
            roadmap_issues(repo_root))
