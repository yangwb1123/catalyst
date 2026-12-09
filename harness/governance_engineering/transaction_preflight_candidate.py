"""Standalone ADR-0150 source evidence; not an active Registry profile."""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys
from types import MappingProxyType

if not __package__:
    sys.path.insert(0, str(Path(__file__).absolute().parents[1]))

from architecture_decision_record_v2 import validate_document_bytes
from engineering_check_support import (
    _repository_source_records, aggregate_manifest, load_yaml, read_regular_file, real_directory,
)
from governance_engineering import (
    authorized_transaction_spec_unsigned_projection_candidate as unsigned_profile,
    proposal_bound_grant_request_candidate as binding_profile,
)

GO_PACKAGE = "forge-core/internal/transactionpreflight"
PACKAGE_TOKEN = GO_PACKAGE.rsplit("/", 1)[-1]
CHECKER = "harness/governance_engineering/transaction_preflight_candidate.py"
DECISION = "docs/adr/ADR-0150-declared-decision-transaction-consistency-preflight-v1.md"
DECISION_SHA256 = "748c137a7c26d3ac53af60fb6e72c44c9938869b070b853fc0709eaa4f9b204e"
DECISION_BODY_SHA256 = "96c65fbc2f88d59c70c16b33809767dfa5420a468bd53643c24dc40445b85104"
DECISION_SELF_SHA256 = "7617fea4e902c7e9ec4edbcfd3b224de285305713879e6ddd55b24ccd0a28816"
GO_MANIFEST_SHA256 = "89b700d13d8008b1e26759e8dd0338ba08a569f1625d8f4e9b38a1b59b356f03"
GO_SHA256 = MappingProxyType({
    "adversarial_test.go": "ab13bbaeef678a8636daa31c1a8542683c72a2b86f1ded5897c0cf87a7e456e3",
    "codec.go": "e399a0068cc76efd9e8113cd053c13a9981a070fdcfccccd626c653dda58aead",
    "fixture_test.go": "4ef1c6eb70f655850e744f1d9e8b163d2aa695c6b57c0e9209b4a7dec1c667c8",
    "model.go": "1270e0e4735ec389dd4f30f05ec6e43fc942b3e00214ed17495ce5266f06fa18",
    "preflight.go": "6b7ab714b4148010c2cf1c7cd387b386cbee3554aee7847e9dff1648132de96f",
    "preflight_test.go": "fb003f9dd908d36aa788497eadd803a789af385ae470a7837a2efdf4fa1433e7",
    "proofs.go": "e009e17427d471232dc4e6b3bded7d26f48594312dbd38bda0d556f80f3c70b0",
    "reads.go": "60b4417162bd3974c789e87aa448eea8b04102614366b7052dda6f2a89e5771a",
    "shape.go": "97b1d5a3eee3f0a357566cb1c59db15a8b17c19823e23f701e8a842d7d626800",
    "upstream.go": "82a29ba65bddd6d6c1f5a17becb202c8e0423be8e9859c4587c65e670b72b14a",
})

# These are the exact ordinary nonexecutable modes after checkout or copying
# in the group-shared source stage. Special bits, executability and other modes fail.
SOURCE_MODES = (0o644, 0o664)
CATALYST = "catalyst_source"
SCAFFOLD = "scaffolded_project"
PROJECT = ".agent/project.yml"
SCAFFOLD_STATE = ".agent/scaffold-state.json"
SUCCESS_MARKER = "VALID_DECLARED_TRANSACTION_PREFLIGHT_SOURCE_CANDIDATE_V1"
ATS_TOKENS = unsigned_profile.RUNTIME_REFERENCE_TOKENS
PB_TOKENS = binding_profile.RUNTIME_REFERENCE_TOKENS
_UPSTREAM_REFERENCES = MappingProxyType({
    ATS_TOKENS: MappingProxyType({f"{GO_PACKAGE}/fixture_test.go": (0, 1)}),
    PB_TOKENS: MappingProxyType({
        f"{GO_PACKAGE}/fixture_test.go": (0, 1),
        f"{GO_PACKAGE}/preflight_test.go": (0, 1),
        f"{GO_PACKAGE}/upstream.go": (0, 1),
    }),
})
_DECISION_MARKERS = (
    "currently ineligible for repository integration",
    "authorization=none", "plan_authority_binding=not_bound_by_upstream_issuance",
    "committed=false", "verified=false", "Keep this work isolated",
)
_GO_ESCAPE = re.compile(rb"\\(?:x([0-9a-fA-F]{2})|u([0-9a-fA-F]{4})|U([0-9a-fA-F]{8})|([0-7]{3}))")


def _present(path):
    try:
        path.lstat()
    except FileNotFoundError:
        return False
    return True


def _unique_mapping(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate scaffold ledger field: {key}")
        result[key] = value
    return result


def _canonical_path(value):
    return (isinstance(value, str) and bool(value)
            and "\\" not in value and "\0" not in value and not value.startswith("/")
            and all(part not in ("", ".", "..") and ":" not in part
                    and not part.endswith((" ", ".")) for part in value.split("/")))


def _scaffold_ledger_issues(repo_root):
    try:
        raw = read_regular_file(repo_root / SCAFFOLD_STATE, SCAFFOLD_STATE,
                                16 * 1024 * 1024, (0o600, 0o640, 0o644))
        state = json.loads(raw, object_pairs_hook=_unique_mapping)
    except (OSError, ValueError, RecursionError) as error:
        return [f"{SCAFFOLD_STATE}: scaffold ledger unreadable: {error}"]
    if (not isinstance(state, dict) or set(state) != {"version", "copied"}
            or type(state["version"]) is not int or state["version"] != 1
            or not isinstance(state["copied"], list)):
        return [f"{SCAFFOLD_STATE}: scaffold ledger shape drifted"]
    copied = state["copied"]
    if any(not _canonical_path(value) for value in copied) or len(copied) != len(set(copied)):
        return [f"{SCAFFOLD_STATE}: copied paths must be canonical and unique"]
    package = GO_PACKAGE.casefold()
    return [f"{SCAFFOLD_STATE}: scaffold cannot own Catalyst-only source {value}"
            for value in copied if value.casefold() == package
            or value.casefold().startswith(f"{package}/")]


def _repository_flavor(repo_root):
    data, error = load_yaml(repo_root / PROJECT)
    if error or not isinstance(data, dict):
        return None, [f"{PROJECT}: repository identity unreadable: {error or 'expected mapping'}"]
    try:
        has_state = _present(repo_root / SCAFFOLD_STATE)
    except OSError as error:
        return None, [f"{SCAFFOLD_STATE}: scaffold identity unreadable: {error}"]
    flavor = data.get("repository_flavor")
    if flavor == CATALYST and not has_state:
        return flavor, []
    if flavor == SCAFFOLD and has_state:
        return flavor, _scaffold_ledger_issues(repo_root)
    return None, [f"{PROJECT}: requires explicit Catalyst identity or physical scaffold ledger"]


def _decision_issues(repo_root, flavor):
    path = repo_root / DECISION
    try:
        if flavor == SCAFFOLD and not _present(path):
            return []  # A scaffold need not carry this proposed source decision.
        raw = read_regular_file(path, DECISION, 256 * 1024, SOURCE_MODES)
        metadata = validate_document_bytes(raw, path.name)
        normalized = " ".join(raw.decode("utf-8").split())
    except (OSError, ValueError) as error:
        return [f"{DECISION}: Proposed ADR failed: {error}"]
    expected = {
        "status": "proposed", "acceptance_id": None, "accepted_at_unix_ms": None,
        "body_sha256": DECISION_BODY_SHA256, "self_sha256": DECISION_SELF_SHA256,
    }
    issues = [f"{DECISION}: {field} drifted" for field, value in expected.items()
              if metadata.get(field) != value]
    if hashlib.sha256(raw).hexdigest() != DECISION_SHA256:
        issues.append(f"{DECISION}: physical pin drifted")
    issues.extend(f"{DECISION}: boundary marker {marker!r} missing"
                  for marker in _DECISION_MARKERS if marker not in normalized)
    return issues


def _upstream_reference_issues(relative, raw):
    issues = []
    for tokens, expected_by_path in _UPSTREAM_REFERENCES.items():
        expected = expected_by_path.get(relative, (0, 0))
        observed = tuple(raw.lower().count(token.lower().encode("utf-8")) for token in tokens)
        if observed != expected:
            label = "unsigned ATS" if tokens == ATS_TOKENS else "proposal-bound Grant request"
            issues.append(f"{relative}: {label} reference counts {observed} != {expected}")
    return issues


def _go_package_issues(repo_root, flavor):
    try:
        if flavor == SCAFFOLD:
            if _present(repo_root / GO_PACKAGE):
                return [f"{GO_PACKAGE}: scaffold cannot contain Catalyst-only source"]
            return []
        root = real_directory(repo_root, GO_PACKAGE, "candidate Go source")
        if {entry.name for entry in root.iterdir()} != set(GO_SHA256):
            return [f"{GO_PACKAGE}: exact10 candidate Go path closure drifted"]
    except OSError as error:
        return [f"{GO_PACKAGE}: candidate Go package unreadable: {error}"]
    issues, rows = [], []
    for name, expected in GO_SHA256.items():
        relative = f"{GO_PACKAGE}/{name}"
        try:
            raw = read_regular_file(repo_root / relative, relative, 1024 * 1024, SOURCE_MODES)
        except (OSError, ValueError) as error:
            issues.append(f"{relative}: candidate Go source unreadable: {error}")
            continue
        digest = hashlib.sha256(raw).hexdigest()
        rows.append((relative, digest))
        if digest != expected:
            issues.append(f"{relative}: physical pin drifted")
        issues.extend(_upstream_reference_issues(relative, raw))
    if len(rows) != len(GO_SHA256) or aggregate_manifest(rows) != GO_MANIFEST_SHA256:
        issues.append(f"{GO_PACKAGE}: exact10 candidate Go manifest drifted")
    return issues


def _go_ascii_escape(match):
    for digits, base in zip(match.groups(), (16, 16, 16, 8)):
        if digits is not None:
            value = int(digits, base)
            return bytes([value]) if 0 < value < 128 else match[0]
    return match[0]


def _consumer_issues(repo_root, flavor):
    # Use the same bounded physical source traversal as the owning profiles.
    # In Go also check the ASCII forms a quoted import or raw string can decode
    # to. This is deliberately lexical; it does not execute generators or code.
    token = PACKAGE_TOKEN.encode("ascii")
    # v45 may copy the checker as source only. Its exact bytes and ownership
    # are checked by the active Registry admission; no Go package is copied.
    allowed = {CHECKER: 1} if flavor == CATALYST or _present(repo_root / CHECKER) else {}
    if flavor == CATALYST:
        allowed.update({f"{GO_PACKAGE}/{name}": 2 if name == "model.go" else 1 for name in GO_SHA256})
    issues, seen = [], set()
    label = "transaction preflight"
    for relative, raw in _repository_source_records(repo_root, issues, label):
        expected, observed = allowed.get(relative), raw.lower().count(token)
        if expected is not None:
            seen.add(relative)
            if observed != expected:
                issues.append(f"{relative}: unauthorized {label} allowed reference count drifted")
        elif observed or (relative.lower().endswith(".go") and token in
                          _GO_ESCAPE.sub(_go_ascii_escape, raw.replace(b"\r", b"")).lower()):
            issues.append(f"{relative}: unauthorized {label} runtime consumer")
    issues.extend(f"{relative}: required {label} allowed reference path missing"
                  for relative in sorted(set(allowed) - seen))
    return issues


def _candidate_check(repo_root):
    repo_root = Path(repo_root).absolute()
    flavor, issues = _repository_flavor(repo_root)
    if issues:
        return flavor, issues
    issues.extend(_decision_issues(repo_root, flavor))
    issues.extend(_go_package_issues(repo_root, flavor))
    issues.extend(_consumer_issues(repo_root, flavor))
    return flavor, issues


def candidate_issues(repo_root):
    """Return issues independently of the active Registry gate."""
    return _candidate_check(repo_root)[1]


def candidate_upstream_additions(repo_root):
    """Return fresh, checked additions for a future profile, never apply them.

    This is source evidence only. A scaffold or any failure contributes no paths.
    Existing profile maps, checkers and Registry version remain untouched.
    """
    flavor, issues = _candidate_check(repo_root)
    if issues or flavor != CATALYST:
        return {}, issues
    return {tokens: dict(counts) for tokens, counts in _UPSTREAM_REFERENCES.items()}, []


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repo_root", type=Path)
    args = parser.parse_args(argv)
    flavor, issues = _candidate_check(args.repo_root)
    if issues:
        print("\n".join(issues), file=sys.stderr)
        return 1
    print(f"{SUCCESS_MARKER} {flavor}: source evidence only; Registry unchanged")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
