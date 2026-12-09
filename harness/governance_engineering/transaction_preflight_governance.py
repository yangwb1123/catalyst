"""Registry v45 source-only admission of the exact Candidate preflight package."""

import hashlib
import json
from pathlib import Path

from architecture_decision_record_v2 import validate_document_bytes
from engineering_check_support import read_regular_file
from governance_engineering import transaction_preflight_candidate as candidate
from governance_engineering.registry_version import (
    ACTIVE_POLICY_SHA256, ACTIVE_REGISTRY_VERSION, PREFLIGHT_POLICY_KEY,
    PREDECESSOR_SCOPE_SHA256,
)

POLICY = ".agent/engineering/governance-contracts.yml"
GOVERNANCE_DECISION = "docs/adr/ADR-0154-transaction-preflight-source-governance-registry-v45.md"
DECISION_SHA256 = "2ea5542f0c02087d2e64d9484878224373a0454db5212f20918ea1616da29720"
DECISION_BODY_SHA256 = "c9e67380c8165ade3d77c5836a6df1313d4cb66f69b86094985379e6abdd3477"
DECISION_SELF_SHA256 = "e4af17909c3751f5b9fd0a66a6b9f567710cd8abafd434b42afb8e9d28df35fe"
SOURCE_CHECKER_SHA256 = "4d01f3fa07a7d391d49653b51fb86249a73c0fc416807d43147473dec9bcba08"
PORTABLE_FILES = (
    candidate.DECISION, GOVERNANCE_DECISION,
    "harness/governance_engineering/registry_version.py",
    candidate.CHECKER,
    "harness/governance_engineering/transaction_preflight_governance.py",
)
PIN_TARGETS = {
    "transaction_preflight_v1_source_decision_sha256": candidate.DECISION,
    "transaction_preflight_v1_governance_decision_sha256": GOVERNANCE_DECISION,
    "transaction_preflight_v1_source_checker_sha256": candidate.CHECKER,
}
EXPECTED_PINS = {
    "transaction_preflight_v1_source_decision_sha256": candidate.DECISION_SHA256,
    "transaction_preflight_v1_governance_decision_sha256": DECISION_SHA256,
    "transaction_preflight_v1_source_checker_sha256": SOURCE_CHECKER_SHA256,
}
CANONICAL_REFS = {
    "transaction_preflight_v1_source_decision": candidate.DECISION,
    "transaction_preflight_v1_governance_decision": GOVERNANCE_DECISION,
    "transaction_preflight_v1_source_checker": candidate.CHECKER,
}
CONTRACT = {
    "admission": "catalyst_repository_only_exact_source",
    "authorization_decision": "none",
    "completion": "not_claimed",
    "go_manifest_sha256": candidate.GO_MANIFEST_SHA256,
    "go_package": candidate.GO_PACKAGE,
    "governance_decision": GOVERNANCE_DECISION,
    "scope_sha256": PREDECESSOR_SCOPE_SHA256,
    "source_decision": candidate.DECISION,
    "source_distribution": {"copies": list(PORTABLE_FILES), "copies_go": False},
    "runtime_activation": False,
    "reference_additions": {
        "unsigned_ats": [f"{candidate.GO_PACKAGE}/fixture_test.go"],
        "proposal_bound_grant_request": [
            f"{candidate.GO_PACKAGE}/{name}" for name in
            ("fixture_test.go", "preflight_test.go", "upstream.go")
        ],
    },
}


def _canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def _digest(value):
    return hashlib.sha256(value).hexdigest()


def _policy_issues(data, path, repo):
    if path.absolute() != repo / POLICY:
        return [f"{path}: transaction preflight requires the selected Registry path"]
    try:
        raw = read_regular_file(path, POLICY, 512 * 1024, candidate.SOURCE_MODES)
    except (OSError, ValueError) as error:
        return [f"{path}: transaction preflight Registry unreadable: {error}"]
    if _digest(raw) != ACTIVE_POLICY_SHA256:
        return [f"{path}: transaction preflight requires the exact canonical Registry v45 bytes"]
    issues = []
    if type(data.get("version")) is not int or data["version"] != ACTIVE_REGISTRY_VERSION:
        issues.append(f"{path}: transaction preflight requires the active Registry version")
    if _digest(_canonical(data.get("scope")).encode()) != PREDECESSOR_SCOPE_SHA256:
        issues.append(f"{path}: transaction preflight must preserve the entire Registry v44 scope")
    if _canonical(data.get(PREFLIGHT_POLICY_KEY)) != _canonical(CONTRACT):
        issues.append(f"{path}: transaction preflight declaration drifted")
    for name, expected in (("canonical_refs", CANONICAL_REFS), ("contract_pins", EXPECTED_PINS)):
        values = data.get(name)
        if not isinstance(values, dict) or any(values.get(key) != value for key, value in expected.items()):
            issues.append(f"{path}: transaction preflight {name} drifted")
    return issues


def _portable_issues(repo):
    issues = []
    # The external scaffold manifest independently pins both imported guard
    # modules; the running guard cannot authenticate its own bytes from itself.
    pins = {relative: EXPECTED_PINS[key] for key, relative in PIN_TARGETS.items()}
    for relative in PORTABLE_FILES:
        try:
            raw = read_regular_file(repo / relative, relative, 256 * 1024, candidate.SOURCE_MODES)
            if relative in pins and _digest(raw) != pins[relative]:
                issues.append(f"{relative}: transaction preflight source pin drifted")
            if relative == GOVERNANCE_DECISION:
                meta = validate_document_bytes(raw, Path(relative).name)
                if (meta["status"] != "proposed" or meta["acceptance_id"] is not None
                        or meta["accepted_at_unix_ms"] is not None
                        or meta["body_sha256"] != DECISION_BODY_SHA256
                        or meta["self_sha256"] != DECISION_SELF_SHA256):
                    issues.append(f"{relative}: transaction preflight Proposed decision drifted")
        except (OSError, ValueError) as error:
            issues.append(f"{relative}: transaction preflight source unreadable: {error}")
    return issues


def _scaffold_ownership_issues(repo):
    try:
        raw = read_regular_file(repo / candidate.SCAFFOLD_STATE, candidate.SCAFFOLD_STATE,
                                16 * 1024 * 1024, (0o600, 0o640, 0o644))
        owned = set(json.loads(raw)["copied"])
    except (OSError, ValueError, TypeError, KeyError) as error:
        return [f"{candidate.SCAFFOLD_STATE}: transaction preflight portable ownership unreadable: {error}"]
    return [f"{relative}: Registry v45 scaffold ownership missing"
            for relative in PORTABLE_FILES if relative not in owned]


def checked_admission(data, path, repo_root):
    """Return only validated Catalyst source-reference additions, not authority."""
    repo = Path(repo_root).absolute()
    issues = _policy_issues(data, Path(path), repo)
    if issues:
        return {}, issues
    issues = _portable_issues(repo)
    if issues:
        return {}, issues
    additions, issues = candidate.candidate_upstream_additions(repo)
    if not issues and not additions:
        issues = _scaffold_ownership_issues(repo)
    return ({}, issues) if issues else (additions, [])
