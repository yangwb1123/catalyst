"""Registry v44 pins and boundaries for the ADR-0138/0139 repository candidate."""
from __future__ import annotations

import hashlib
import json
import stat
from posixpath import normpath

from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from architecture_decision_record_v2 import validate_document_bytes
from engineering_check_support import (
    aggregate_manifest, load_yaml, optional_package_manifest_issues, physical_manifest_issues,
    proposed_adr_issues, read_regular_file, real_directory,
    source_reference_closure_issues,
)
from planning_capability_owner_graph_snapshot_contract.constants import MAX_FIXTURE_BYTES, PROFILE_ID, RESULT

from .evidence_claim_portable import EXPECTED_SCOPE

KEY_PREFIX = "planning_capability_owner_graph_snapshot_v1_"
KEY = KEY_PREFIX + "candidate_contract"
STEM = "planning_capability_owner_graph_snapshot"
PYTHON_PACKAGE = f"harness/{STEM}_contract"
CHECKER = f"{PYTHON_PACKAGE}_check.py"
SEMANTIC_TEST = f"harness/test_{STEM}_contract.py"
ADVERSARIAL_TEST = f"harness/test_{STEM}_adversarial.py"
GOVERNANCE_MODULE = f"harness/governance_engineering/{STEM}_candidate.py"
GOVERNANCE_TEST = f"harness/governance_engineering/test_{STEM}_candidate.py"
GO_PACKAGE = "forge-core/internal/planningownergraphsnapshot"
SCHEMA = "docs/contracts/graph-snapshot-planning-capability-owner-v1.schema.json"
GOLDEN = "docs/contracts/fixtures/graph-snapshot-planning-capability-owner-v1.json"
SEMANTIC_DECISION = "docs/adr/ADR-0138-planning-capability-owner-partial-graph-snapshot-v1.md"
GOVERNANCE_DECISION = "docs/adr/ADR-0139-planning-capability-owner-partial-graph-snapshot-governance-registry-v44.md"
SCOPE_SHA256 = "8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c"
ROUTE_SHA256 = "ff3794e9b7f3ce33cdf2a4154caa44ff99b91c0347d069ecb68662d2b1a3a144"
SCAFFOLD_STATE = ".agent/scaffold-state.json"
CATALYST_FLAVOR, SCAFFOLD_FLAVOR = "catalyst_source", "scaffolded_project"
# BEGIN exact artifact pins
PYTHON_SHA256 = {
    f"{PYTHON_PACKAGE}/__init__.py": "d5a718943a6af0d5872f6a464bb3698eeba48ca843ceba141ed4df24ef2aa519",
    f"{PYTHON_PACKAGE}/codec.py": "d11c400e218da1aa9bdf6144dd1d3e074c1d93634c7f51117f85cc0d72f40e58",
    f"{PYTHON_PACKAGE}/constants.py": "0470a31cefe7c05ffd5afaefd489a976eddc843393352f86ce1d28f4914b0ad4",
    f"{PYTHON_PACKAGE}/coverage.py": "a7e98ca44f7e215c2c452fcabc5a45f8fa7ce3f9bbaa54d12f3ccc2e62450ce8",
    f"{PYTHON_PACKAGE}/derive.py": "73f64c099fe5b4c3abf709f895cf9689fe5e44a01774bcf7806418b1afce6d53",
    f"{PYTHON_PACKAGE}/edges.py": "6cccdec76fb6df6e5c957004a0751a29f6ad7b80403f0e3922ee0f0c2fa31914",
    f"{PYTHON_PACKAGE}/fixture.py": "4e41ce331b364746664b3fb6d7046d76bc113614b86f2ab129d7a80ddc446aa9",
    f"{PYTHON_PACKAGE}/inputs.py": "66ac72b0672a8041c70b3214933aef9f7baa6745e564f7c1cabb531eedb4ad7f",
    f"{PYTHON_PACKAGE}/nodes.py": "e37af7a8e982fcc4e31a00305654ee886ff1c9bf36eee72f73321de0efdc531a",
    f"{PYTHON_PACKAGE}/provenance.py": "55ed12a331b991c0b30fdaedfaf9520944114f6ea44ddfe426246233a2f13504",
    f"{PYTHON_PACKAGE}/records.py": "f7076c11ed041614d3a5dfdeef3c75d55efe085598001338e6e0c5467bf4c10d",
    f"{PYTHON_PACKAGE}/request.py": "d9ffc4f8738fcd744b69b30ed7834f2f6037fd8d8e95d7cb3685d0ab26540fe5",
    f"{PYTHON_PACKAGE}/shapes.py": "bd5a4ebe47536b16c88975d0d10e71cb5e8fa1347b17d13e0c488ef6a07e606d",
    f"{PYTHON_PACKAGE}/snapshot.py": "0fa36c0902798e3d82a176be7673cb4ebc512b08679cacfcc4b1178b7af4e874",
    f"{PYTHON_PACKAGE}/validation.py": "0982038accbf2ce88956f71439b29a4cb186353560e9ddf80f9a11cc5b3b4045",
    CHECKER: "db242d97ae18b86f74925c882f10c8a7bd43987a858ab5f29d1dbabf677dd550",
    SEMANTIC_TEST: "44276088c9ae49fe8cedb55b3eb00afe281445f39c3f32cfc5a28e0f230aad06",
    ADVERSARIAL_TEST: "5a715f770468a48407d30b48d0f8728e26942cd63aa33052459128c3eae8134c",
}
PYTHON_PACKAGE_MANIFEST_SHA256 = "8565fd8a979468c4106f5b6982be46c4e80b1e74f76d48e4ecf2b73ce2cf0e39"
PYTHON_MANIFEST_SHA256 = "3b64f1292e7a072d49135bacda802aa0af143dd0b9854e872296167163272c83"
CORE_MANIFEST_SHA256 = "6acee1244658be5b355ecf0470b356231243ba6db79eed9d58d765144cc69874"
GO_SHA256 = {
    "build.go": "e8a89405cb4a6498b985a6ea4d97d73450a1e1e030fcd1e67c9ecf4550e98527",
    "canonical.go": "ee03af6770100b2f1f17b321890a12acc2f74017d4951298c85a687bbbbbc6eb",
    "contract.go": "52fffa94962bd00a810483f0c2a1dedafdb041bb31d435e19b50fe998ba14c4b",
    "contract_test.go": "569c5bed5d851f4c38abbf47377141843d296568c2114edabac3ed0845ef111a",
    "coverage.go": "2218d9f0f3c374696a12ac6e8c8b4b4c3b755b1a77fb76e927e20f93c8c91e7f",
    "decode.go": "af4fa2b44139514f2f4bf8ddc86996e99bfd4fbd5976f5fb21436cb4dbc7c353",
    "edges.go": "e284e461542480f716c37692af83a54dc907f3d28f4785b110a9848c8b624d8a",
    "envelope.go": "0e86f8ffb719ef0f212d90ec1718174828f24dd6fe81b0faab2ff46e30dc3424",
    "inputs.go": "f4c7645c92f429322b12ab26ea9905f6bb3c5b5fb2d399a166b1538fb009bb08",
    "nodes.go": "7b3d22806ca9f857d763b31da66f21bbefdf7c4350d21ee3e30f84e6713a2dec",
    "production.go": "92a2a7878354387f94610125feb1316cce8e4fb9b192e1c458a17ec6cdf322a0",
    "provenance.go": "ccd4be8167e625995416ab92d6c75720aac729051ffe626b63cfa1689f86a155",
    "records.go": "3a45705447d47f32432ca823d93d369892eb45163aed47640515aaba2132fa5d",
    "request.go": "9f94673c0e495116105280f96e3bb93df079710573b22db7b4a6722ae00b9889",
    "snapshot.go": "d9ea5c07e137d01a1aa333ec8e94b39af7c074d0ef49de304d5c2470e14e1be6",
    "types.go": "ccc55df327a45584871a444f94a20f9b9cbfaf959a87f2414e21027b71ebc16e",
}
GO_MANIFEST_SHA256 = "241358b30dce1f4af045a9edaf0f2eb9b77bda0152029e0092bc461661518ae0"
COMPATIBILITY_SHA256 = {
    "docs/contracts/graph-snapshot-v1.schema.json": "9dcaf66cff5b6d10338af6d295c75b2a5925604238cc276f80b68d3783d72bff",
    "docs/contracts/fixtures/graph-snapshot-v1.json": "8ce8418e840c97ef28ed77dfd5112c4c4b7d7ae8d843b714674e102d6322b03e",
    "docs/contracts/graph-snapshot-go-test-source-v1.schema.json": "bfada8bb3d183061f2758bfc3645b56dc038b35d38c3c0b779a8ef32afcd17be",
    "docs/contracts/fixtures/graph-snapshot-go-test-source-v1.json": "df1b25a933ffa2503f750e2209c9866bfe126e273b28c1181bb211ce48cae5e9",
    "docs/contracts/planning-capability-ownership-projection-v1.schema.json": "a2ed6eb754c07478eeaaf2ae73a889ba985553c4220a7b6771be9e6a36078083",
    "docs/contracts/fixtures/planning-capability-ownership-projection-v1.json": "3d0a877bef0939cff5752fc5d602e0d3a90e19639308801008f9d2d9ff139f36",
    "docs/contracts/project-source-snapshot-v1.schema.json": "7e281850579329356090dd19b9f66a8544f7af04c37ac01bca87bad1824a23b1",
    "docs/contracts/fixtures/project-source-snapshot-v1.json": "4b23a9c5896a7b279fb4f7a17a4939791f94489c5311354c8b008fdfe665de89",
    "docs/design/ai-engineering-os/capability-catalog.v1.yml": "bc6efe535539c5f129af51486d8e81b9844b5ee6448fae2bce649fc159658d74",
    "docs/design/ai-engineering-os/capability-skill-map.v1.yml": "bfb2277fe66cd9f0c609b5be10ad77ad0969603edd19e5a6ccbe38b8e3409462",
    "skills/project-snapshot/references/package-manifest.json": "39eb2218a52f7dd78af35e7765a3b942587a9542b726d1ecee4f59381df7cf35",
    "skills/knowledge-graph-curation/references/package-manifest.json": "5f3f240f7ebaaacc9b06945367e9f6bef9cfeb03df4dcae6d2fbbd7f36ae393f",
}
COMPATIBILITY_MANIFEST_SHA256 = "d9c63b14eb77aed1b28f085e98aa6e7cf369ca24ac674383b5b0ff0caa6df99e"
ADR_SHA256 = {
    SEMANTIC_DECISION: (
        "0946aeeb2c8cf8f599335f44b48c860e5504b9bbb5c38b266c3cdf9a4aef7376",
        "4b0f850f78febdda22955fb97be6a9a4c00e61450f7dc4989d3a916bfac7c8db",
        "5d3920aeeefcf758d4870ce421e1f126fde5ef1428473a04e5c99049c55bbb1b",
    ),
    GOVERNANCE_DECISION: (
        "97e295b7a27036041e858ffbfbaae5189100057d9e4751cdb60dff7e12af8535",
        "4f89537ff6924f051069388c800aeb82da03457d3f433a8acbe0a254ffae5189",
        "18ff0e2d0b363e1b2b30f8dbdc36db0d85b9532ff47c39ddd47ef71c2ec086a8",
    ),
}
GOLDEN_SEALS = {
    "coverage_sha256": "f952626f731c1247df9dd5660f394ed1a8b359d1a447a19d0b23ab93ee7fe303",
    "crosswalk_set_sha256": "682243faa0b3c431ff4617d98fa991518d058ac17c4ed3e5fe18b07454765676",
    "edge_set_sha256": "5dd5bf7c6c91c8c04f642eb4888437cac86a5fc2a23e81dfce3b4935c81c9fbc",
    "envelope_sha256": "ce956a1dbbb349492e5a0c910294736fa3bc3397160ae099212b38fe47b337bb",
    "extractor_set_sha256": "dae8f462d042a780625af879c84849ab43df49e97f71098daa8f8f44cf0dd007",
    "node_set_sha256": "55b58b6f9da9c72cabcc920bcaba772bfef2e83ff44ec5feb590505391141834",
    "request_sha256": "eefd23216664dc1e63e6a47b742b85e6ed6460c0d79824bd468dcd1b004eaa16",
    "snapshot_identity_sha256": "f788ac568e5db7a3d7150fae3cdd71802e4f663b2cce384fcc7126f89187a672",
    "snapshot_sha256": "84d55d7a29ae944281a094ba666d346a6f296b7d1c77f4d1295317c1b88ee35f",
    "source_set_sha256": "e4bb166c036e7c71490b01f3669bff556becc8a161289265a44e51921ebd5f47",
    "unresolved_edge_set_sha256": "9e230ffb457268330618c841667ed59d3d452497c573767c7d8b2aa4a7979707",
    "unresolved_node_set_sha256": "17d9ad0f4d2d35ef95bf6c20b83fda7b8695fb95f702b1f353dd6387ad7749c8",
}
SCHEMA_SHA256 = "ad78e86ecd84c855491088ce6b7fb8de3f652e09dfff20bc940e7bd8e21e7688"
GOLDEN_SHA256 = "cf2be5e8bec4269106fe8f4e4f79a98a9969ebc37be9526861c3886129e15868"
# END exact artifact pins
PACKAGE_SHA256 = {path: digest for path, digest in PYTHON_SHA256.items()
                  if path.startswith(f"{PYTHON_PACKAGE}/")}
CORE_SHA256 = {SEMANTIC_DECISION: ADR_SHA256[SEMANTIC_DECISION][0],
               SCHEMA: SCHEMA_SHA256, GOLDEN: GOLDEN_SHA256, **PYTHON_SHA256}
SCAFFOLD_OWNERS = frozenset((*CORE_SHA256, GOVERNANCE_DECISION,
                             GOVERNANCE_MODULE, GOVERNANCE_TEST))

ATTESTATIONS = {f"{name}_attestation": False for name in (
    "approval_authentication", "authority", "authorization", "binding_authentication",
    "cas", "completion", "content_provenance", "effect", "event_append", "execution",
    "grant_authentication", "hard_guard", "instruction", "outcome", "permission",
    "persistence", "principal_authentication", "source_resolution", "transition",
    "truth", "usage_measurement", "verifier_independence",
)}
COMPLETION = {
    "planning_capability_owner_graph_snapshot_repository_slice_complete": True,
    "planning_capability_owner_graph_snapshot_complete": False,
    "owner_identity_authentication_complete": False,
    "owner_skill_physical_resolution_complete": False,
    "policy_semantics_complete": False,
    "freshness_attestation_complete": False,
    "multi_surface_system_knowledge_graph_complete": False,
    "change_impact_traversal_complete": False,
    "cost_risk_assessment_complete": False,
    "g3_assessment_join_complete": False,
    "authority_promotion_complete": False,
}
DETECTOR_ID = f"governance.{KEY_PREFIX}candidate"
DETECTOR = {
    "argv": ["python3", CHECKER, "--golden", "."],
    "adapter": "standalone.planningCapabilityOwnerGraphSnapshotV1PinnedGolden",
    "positive": "test_registry_is_v44_scope_neutral_narrow_repository_slice_candidate",
    "negative": "test_scope_argv_authority_completion_and_distribution_drift_fail_closed",
}
CONTRACT = {
    "profile_id": PROFILE_ID, "decision_status": "proposed",
    "delivery": "source_distributed_python_projection_with_catalyst_repository_only_go_parity",
    "mode": "exact_two_input_declared_planning_primary_owner_partial_graph_projection",
    "input_boundary": {
        "checker_argv": DETECTOR["argv"],
        "detector_validates_only_the_pinned_golden": True,
        "explicit_file_mode_is_standalone_not_registry_supplied": True,
        "stdin_repository_discovery_clock_database_network_or_cache": False,
    },
    "graph_projection": {
        "typed_source_count": 2, "extractor_count": 1, "golden_node_count": 178,
        "golden_edge_count": 140, "coverage_surface_count": 11,
        "owner_policy": "partial", "other_surfaces": "not_observed",
        "locator_source": "project_source_snapshot",
        "freshness": "unknown", "system_knowledge_status": "unknown",
        "observed_at_unix_ms": None, "expires_at_unix_ms": None,
    },
    "implementation": {
        "python": "source_distributed_strict_pure_contract_with_prior_dependencies",
        "go": "catalyst_repository_only_exact16_cross_language_parity_not_scaffolded",
        "exact_two_language_golden": True, "rust_parity_claimed": False,
    },
    "source_distribution": {
        "copies_exact_twenty_one_file_core_and_three_file_governance": True,
        "retains_exact_fifty_three_prior_owners_without_reownership": True,
        "copies_go_rust_or_runtime_registration": False,
        "installs_skill_route_adapter_service_command_pdp_controller_or_runtime": False,
        "adds_registry_scope_kind_evaluator_producer_projector_or_runtime_profile": False,
    },
    "effective_semantics": {
        "source_authentication_state": "not_evaluated",
        "repository_authentication_state": "not_evaluated",
        "owner_authentication_state": "not_evaluated",
        "physical_skill_resolution_state": "not_performed",
        "policy_semantics_state": "not_evaluated", "impact_state": "unknown",
        "satisfies_g3_or_assessment_join": False, "authorization_decision": "none",
        "persistence": "none",
    },
    "completion": COMPLETION, "attestations": ATTESTATIONS, "positive_result": RESULT,
    "persistence": "none",
}
CANONICAL_REFS = {KEY_PREFIX + key: value for key, value in {
    "schema": SCHEMA, "golden_fixture": GOLDEN, "checker": CHECKER,
    "semantic_decision": SEMANTIC_DECISION, "governance_decision": GOVERNANCE_DECISION,
}.items()}
POLICY_PIN_TARGETS = {KEY_PREFIX + key: value for key, value in {
    "schema_sha256": SCHEMA, "golden_fixture_sha256": GOLDEN,
    "decision_sha256": SEMANTIC_DECISION, "governance_decision_sha256": GOVERNANCE_DECISION,
}.items()}
PINS = {KEY_PREFIX + key: value for key, value in {
    "schema_sha256": SCHEMA_SHA256, "golden_fixture_sha256": GOLDEN_SHA256,
    "decision_sha256": ADR_SHA256[SEMANTIC_DECISION][0],
    "governance_decision_sha256": ADR_SHA256[GOVERNANCE_DECISION][0],
    "python_package_manifest_sha256": PYTHON_PACKAGE_MANIFEST_SHA256,
    "python_manifest_sha256": PYTHON_MANIFEST_SHA256,
    "source_manifest_sha256": CORE_MANIFEST_SHA256,
    "go_manifest_sha256": GO_MANIFEST_SHA256,
    "compatibility_manifest_sha256": COMPATIBILITY_MANIFEST_SHA256,
    **GOLDEN_SEALS,
}.items()}
REFERENCE_IMPLEMENTATIONS = {KEY_PREFIX + key: value for key, value in {
    "python": {"ref": PYTHON_PACKAGE, "projection": CONTRACT["implementation"]["python"]},
    "python_checker": {"ref": CHECKER,
        "projection": "source_distributed_pinned_golden_or_explicit_file_checker"},
    "go": {"ref": GO_PACKAGE, "projection": CONTRACT["implementation"]["go"]},
}.items()}
NON_CAPABILITY = (
    "ADR-0138/0139 only cross-bind two caller-supplied exact planning ownership and "
    "bounded project source artifacts for a declared partial owner graph; Registry v44 "
    "marks only the narrow repository-slice completion true, keeps the other ten completion "
    "claims and twenty-two attestations false, keeps owner_policy partial, other surfaces "
    "not_observed, system and freshness unknown, observed and expiry times null, preserves "
    "every prior owner and completion claim, and does not authenticate sources or owners, "
    "resolve physical Skills or policy, assess change impact or Cost/Risk, satisfy G3 or "
    "Assessment Join, or authorize, persist, execute or attest any effect; source distribution "
    "installs no Skill, route, adapter, command, service, Rust or Catalyst Go runtime"
)


def _mapping(value):
    return value if isinstance(value, dict) else {}


def _canonical(value):
    try:
        return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False)
    except (TypeError, ValueError, RecursionError):
        return ""


def _compact(value):
    return "".join(filter(str.isalnum, value.lower()))


def registry_issues(data, path):
    issues = []
    if type(data.get("version")) is not int or data["version"] != ACTIVE_REGISTRY_VERSION:
        issues.append(f"{path}: planning owner graph candidate requires Registry v{ACTIVE_REGISTRY_VERSION}")
    if _canonical(data.get(KEY)) != _canonical(CONTRACT):
        issues.append(f"{path}: planning owner graph candidate contract drifted")
    scope = data.get("scope")
    if scope != EXPECTED_SCOPE or hashlib.sha256(_canonical(scope).encode()).hexdigest() != SCOPE_SHA256:
        issues.append(f"{path}: planning owner graph cannot expand the complete Registry scope")
    for field, expected in (("canonical_refs", CANONICAL_REFS), ("contract_pins", PINS),
                            ("reference_implementations", REFERENCE_IMPLEMENTATIONS)):
        actual = _mapping(data.get(field))
        owned = {name: value for name, value in actual.items()
                 if isinstance(name, str) and _compact(KEY_PREFIX) in _compact(name)}
        if owned != expected:
            issues.append(f"{path}: planning owner graph {field} drifted")
    prior_key = "grant_request_set_v1_candidate_contract"
    prior = _mapping(_mapping(data.get(prior_key)).get("completion"))
    if prior.get("grant_request_set_structural_repository_slice_complete") is not True:
        issues.append(f"{path}: prior GrantRequestSet narrow completion must remain true")
    non_capabilities = data.get("non_capabilities")
    if not isinstance(non_capabilities, list) or non_capabilities.count(NON_CAPABILITY) != 1:
        issues.append(f"{path}: planning owner graph non-capability drifted")
    return issues


def _repository_flavor(repo_root):
    data, error = load_yaml(repo_root / ".agent/project.yml")
    if error: return None
    flavor = _mapping(data).get("repository_flavor")
    try:
        (repo_root / SCAFFOLD_STATE).lstat()
        return SCAFFOLD_FLAVOR if flavor == SCAFFOLD_FLAVOR else None
    except FileNotFoundError:
        return CATALYST_FLAVOR if flavor == CATALYST_FLAVOR else None
    except OSError: return None


def _canonical_path(value):
    return (isinstance(value, str) and "\\" not in value and "\0" not in value
            and all(part not in ("", ".", "..") and ":" not in part
                    and not part.endswith((" ", ".")) for part in value.split("/")))


def repository_flavor_issues(repo_root):
    flavor = _repository_flavor(repo_root)
    if flavor is None:
        return ["planning owner graph requires explicit Catalyst identity or scaffold ledger"]
    if flavor == CATALYST_FLAVOR: return []
    try:
        raw = read_regular_file(repo_root / SCAFFOLD_STATE, SCAFFOLD_STATE,
                                16 * 1024 * 1024, (0o600, 0o640, 0o644))
        state = json.loads(raw)
    except (OSError, UnicodeError, ValueError) as error:
        return [f"{SCAFFOLD_STATE}: scaffold ledger is unreadable: {error}"]
    if (not isinstance(state, dict) or set(state) != {"version", "copied"}
            or type(state.get("version")) is not int or state["version"] != 1
            or not isinstance(state.get("copied"), list)):
        return [f"{SCAFFOLD_STATE}: scaffold ledger shape drifted"]
    copied = state["copied"]
    if any(not _canonical_path(path) for path in copied) or len(copied) != len(set(copied)):
        return [f"{SCAFFOLD_STATE}: copied paths must be canonical and unique"]
    missing = sorted(SCAFFOLD_OWNERS - set(copied))
    return [f"{SCAFFOLD_STATE}: planning owner graph exact24 files missing: {missing}"] if missing else []


def artifact_issues(repo_root):
    label = "planning owner graph"
    try:
        package = real_directory(repo_root, PYTHON_PACKAGE, label)
        filenames = {entry.name for entry in package.iterdir()}
    except OSError as error:
        return [f"{PYTHON_PACKAGE}: source package unreadable: {error}"]
    expected = {path.rsplit("/", 1)[-1] for path in PACKAGE_SHA256}
    issues = [] if filenames == expected else [f"{PYTHON_PACKAGE}: exact15 files drifted"]
    for paths, aggregate, role in (
            (PACKAGE_SHA256, PYTHON_PACKAGE_MANIFEST_SHA256, "Python package"),
            (PYTHON_SHA256, PYTHON_MANIFEST_SHA256, "Python evidence"),
            (CORE_SHA256, CORE_MANIFEST_SHA256, "source core")):
        issues += physical_manifest_issues(repo_root, paths, aggregate, f"{label} {role}")
    try:
        compatibility = {path: hashlib.sha256(read_regular_file(
            repo_root / path, path, modes=(0o644, 0o664))).hexdigest()
            for path in COMPATIBILITY_SHA256}
        if (compatibility != COMPATIBILITY_SHA256 or
                aggregate_manifest(compatibility.items()) != COMPATIBILITY_MANIFEST_SHA256):
            issues.append("planning owner graph compatibility pins drifted")
    except (OSError, ValueError) as error:
        issues.append(f"planning owner graph compatibility input unreadable: {error}")
    return issues


def go_parity_issues(repo_root):
    return optional_package_manifest_issues(repo_root, GO_PACKAGE, GO_SHA256,
        GO_MANIFEST_SHA256, "Catalyst planning owner graph Go parity",
        _repository_flavor(repo_root), CATALYST_FLAVOR, SCAFFOLD_FLAVOR)


def golden_issues(repo_root):
    try:
        raw = read_regular_file(repo_root / GOLDEN, GOLDEN, MAX_FIXTURE_BYTES)
        expected = _mapping(_mapping(json.loads(raw)).get("expected"))
    except (OSError, ValueError) as error:
        return [f"planning owner graph exact golden failed: {error}"]
    pinned = {**GOLDEN_SEALS, "node_count": 178, "edge_count": 140}
    return [f"planning owner graph golden {key} drifted"
            for key, value in pinned.items() if expected.get(key) != value]


def adr_issues(repo_root):
    issues = []
    markers = {
        SEMANTIC_DECISION: ("two typed source records", "not_observed", "remains Proposed"),
        GOVERNANCE_DECISION: ("Registry v44", "exactly twenty-four files", "initially false"),
    }
    for relative, (physical, body, self_digest) in ADR_SHA256.items():
        issues += proposed_adr_issues(repo_root, relative, physical, body, self_digest,
                                      markers[relative], validate_document_bytes)
    return issues


def detector_issues(agent_root):
    data, error = load_yaml(agent_root / "engineering/detectors.yml")
    detectors = _mapping(data).get("detectors")
    if error or not isinstance(detectors, list):
        return ["planning owner graph detector inventory unreadable"]
    items = [item for item in detectors if _mapping(item).get("id") == DETECTOR_ID]
    tests = {polarity: {"path": GOVERNANCE_TEST, "contains": DETECTOR[polarity]}
             for polarity in ("positive", "negative")}
    expected = {
        "id": DETECTOR_ID, "version": "1.0.0", "state": "shadow",
        "rule_refs": ["TRUTH-001", "TRUTH-002"],
        "implementation": {"argv": DETECTOR["argv"], "cwd": "repo_root", "shell": False},
        "invocation": {"owner": "operator", "adapter": DETECTOR["adapter"],
                       "acceptance_criterion": None, "load_bearing": False},
        "fail_closed": True, "tests": tests,
    }
    issues = [] if _canonical(items) == _canonical([expected]) else [
        "planning owner graph checker-only shadow or detector argv drifted"]
    uses = [_mapping(_mapping(item).get("implementation")).get("argv") for item in detectors]
    if sum(any(isinstance(value, str) and normpath(value.replace("\\", "/")) == CHECKER
               for value in argv) for argv in uses if isinstance(argv, list)) != 1:
        issues.append("planning owner graph checker requires exactly one detector")
    return issues


def _is_candidate_reference(value):
    compact = _compact(value)
    return any(_compact(token) in compact for token in (
        STEM, PROFILE_ID, GO_PACKAGE.rsplit("/", 1)[-1], "PlanningOwnerGraphSnapshot",
        "graph-snapshot-planning-capability-owner-v1",
    ))


def _skill_inventory_issues(repo_root, agent_root):
    issues = []
    for root in (agent_root / "skills", repo_root / "skills"):
        for path in root.rglob("*"):
            relative = path.relative_to(repo_root).as_posix()
            try:
                if stat.S_ISDIR(path.lstat().st_mode): continue
                if path.suffix == ".pyc" and "__pycache__" in path.parts: continue
                raw = read_regular_file(path, relative, 1024 * 1024,
                                        (0o600, 0o640, 0o644, 0o664, 0o755))
            except (OSError, ValueError) as error:
                issues.append(f"{relative}: Skill inventory unreadable: {error}")
                continue
            if _is_candidate_reference(f"{relative}\n{raw.decode(errors='replace')}"):
                issues.append(f"{relative}: planning owner graph candidate cannot install a Skill")
    return issues


def wiring_issues(agent_root, repo_root):
    from agent_engineering.contract import EXTENSION_REFS
    activation, a_error = load_yaml(agent_root / "engineering/activation.yml")
    disciplines, d_error = load_yaml(agent_root / "engineering/disciplines.yml")
    routes, r_error = load_yaml(agent_root / "engineering/context-routes.yml")
    if a_error or d_error or r_error:
        return ["planning owner graph Agent Engineering wiring is unreadable"]
    refs = _mapping(_mapping(activation).get("canonical_extension_refs"))
    issues = [] if refs == EXTENSION_REFS else ["planning owner graph activation projection drifted"]
    issues.extend(f"planning owner graph activation ref {key} drifted"
                  for key, value in CANONICAL_REFS.items() if refs.get(key) != value)
    records = _mapping(disciplines).get("disciplines") or []
    assets = next((item.get("assets", []) for item in records
                   if isinstance(item, dict) and item.get("id") == "contract"), [])
    issues.extend(f"planning owner graph contract asset missing: {value}"
                  for value in CANONICAL_REFS.values() if value not in assets)
    projection = {"base_required": _mapping(_mapping(routes).get("selection")).get("base_required"),
        "routes": [{"id": row.get("id"), "include": row.get("include", [])}
                   for row in (_mapping(routes).get("routes") or []) if isinstance(row, dict)]}
    if hashlib.sha256(_canonical(projection).encode()).hexdigest() != ROUTE_SHA256:
        issues.append("planning owner graph context-route inclusion projection drifted")
    canonical_routes = _canonical(routes)
    if not canonical_routes or _is_candidate_reference(canonical_routes):
        issues.append("planning owner graph candidate cannot enter a context route")
    return issues + _skill_inventory_issues(repo_root, agent_root)


RUNTIME_REFERENCE_TOKENS = (f"{STEM}_contract", GO_PACKAGE.rsplit("/", 1)[-1])
RUNTIME_REFERENCE_ALLOWED_COUNTS = {
    **{f"{GO_PACKAGE}/{name}": (0, 2 if name == "contract.go" else 1) for name in GO_SHA256},
    CHECKER: (3, 0), SEMANTIC_TEST: (7, 0), ADVERSARIAL_TEST: (6, 0), GOVERNANCE_MODULE: (1, 2),
    "harness/agent_engineering/contract.py": (1, 0), "harness/agent_engineering/support.py": (0, 1),
    "harness/test_governance_engineering_integration.py": (1, 0),
    "harness/scaffold/planning-capability-owner-graph-snapshot-copy-fragment.mjs": (1, 0),
    "harness/scaffold/planning-capability-owner-graph-snapshot-v43-projection.mjs": (0, 2),
}


def runtime_reference_issues(repo_root):
    allowed = RUNTIME_REFERENCE_ALLOWED_COUNTS
    if _repository_flavor(repo_root) == SCAFFOLD_FLAVOR:
        prefixes = (f"{GO_PACKAGE}/", "harness/scaffold/")
        allowed = {path: counts for path, counts in allowed.items()
                   if not path.startswith(prefixes)}
    return source_reference_closure_issues(repo_root, RUNTIME_REFERENCE_TOKENS,
                                           allowed, "planning owner graph")


def roadmap_issues(repo_root):
    if _repository_flavor(repo_root) != CATALYST_FLAVOR: return []
    relative = "docs/design/ai-engineering-os/implementation-roadmap.md"
    try:
        lines = read_regular_file(repo_root / relative, relative).decode().splitlines()
    except (OSError, ValueError) as error:
        return [f"{relative}: planning owner graph roadmap unreadable: {error}"]
    marker = "Wave 2–C4 Planning Capability Owner Partial Graph Snapshot repository"
    entries = [line for line in lines if marker in line]
    issues = [] if len(entries) == 1 and entries[0].startswith(
        f"- [x] DONE — {marker} slice（ADR-0138/0139）：") else [
        f"{relative}: planning owner graph must be one checked narrow repository slice"]
    required = ("建确定性 extractor", "extractor coverage", "seed → direct/transitive",
                "compatibility、reversibility、migration", "Cost 与 Risk 独立量化",
                "根据 impact/risk 派生", "图作为可重建索引")
    if any([line.startswith("- [ ] ") for line in lines if token in line] != [True]
           for token in required):
        issues.append(f"{relative}: broader Wave 2 work must remain open")
    return issues

def integration_issues(data, path, repo_root, agent_root):
    return (registry_issues(data, path) + repository_flavor_issues(repo_root)
            + artifact_issues(repo_root) + golden_issues(repo_root)
            + go_parity_issues(repo_root) + runtime_reference_issues(repo_root)
            + detector_issues(agent_root) + wiring_issues(agent_root, repo_root)
            + adr_issues(repo_root) + roadmap_issues(repo_root))
