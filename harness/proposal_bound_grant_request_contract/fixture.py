"""Deterministic proposal-bound GrantRequest golden fixture."""

from __future__ import annotations

import copy
import hashlib
from pathlib import Path

from approval_record_contract.record import approval_ref, seal_record
from authorized_transaction_spec_contract import (
    derive_projection_closure, golden_projection_closure,
)
from capability_grant_contract.grant import grant_sha256, validate_grant

from .closure import decode_closure, derive_closure
from .codec import ContractError, canonical_json, read_bounded_file
from .constants import FIXTURE_PATH, MAX_CLOSURE_BYTES, PROPOSAL_ARTIFACT_KIND
from .relations import derive_request

GOLDEN_SHA256 = "75c3f28c91ea30d6f988bdc4576dddb3d9a99c42a718f1343fd1075bc8b73074"


def _seal_grant(candidate: dict[str, object]) -> dict[str, object]:
    grant = copy.deepcopy(candidate)
    grant["grant_id"], grant["grant_sha256"] = "", ""
    digest = grant_sha256(grant)
    grant["grant_id"] = f"capability-grant-{digest}"
    grant["grant_sha256"] = digest
    return validate_grant(grant)


def _proposal_approval(base: dict[str, object]) -> dict[str, object]:
    transaction = base["transaction"]
    approval = copy.deepcopy(base["approval_records"][0])
    approval["approval_id"], approval["approval_sha256"] = "", ""
    approval["bindings"]["artifacts"] = [{
        "artifact_kind": PROPOSAL_ARTIFACT_KIND,
        "artifact_ref": transaction["decision_transaction_id"],
        "artifact_sha256": transaction["decision_transaction_sha256"],
    }]
    return seal_record(approval)


def golden_closure() -> dict[str, object]:
    base = golden_projection_closure()
    transaction = copy.deepcopy(base["transaction"])
    action = copy.deepcopy(base["requested_action"])
    approval = _proposal_approval(base)
    grant = copy.deepcopy(base["capability_grant"])
    grant["approval_refs"] = [approval_ref(approval)]
    temporary_grant = _seal_grant(grant)
    temporary_ats = derive_projection_closure(
        transaction, temporary_grant, action, [approval])
    request = derive_request(
        temporary_ats, requested_at_unix_ms=1_795_000_000_000,
        expires_at_unix_ms=1_795_000_300_000, requested_ttl_ms=3_600_000,
        idempotency_key="proposal-bound-grant-request-fixture-v1")
    grant["bindings"]["grant_request_sha256"] = request["request_sha256"]
    final_grant = _seal_grant(grant)
    final_ats = derive_projection_closure(transaction, final_grant, action, [approval])
    final_request = derive_request(
        final_ats, requested_at_unix_ms=request["requested_at_unix_ms"],
        expires_at_unix_ms=request["expires_at_unix_ms"],
        requested_ttl_ms=request["requested_ttl_ms"],
        idempotency_key=request["idempotency_key"])
    if final_request != request:
        raise ContractError("fixture request changed after Grant request-digest binding")
    return derive_closure(final_ats, final_request)


def load_golden(repo_root: Path) -> dict[str, object]:
    raw = read_bounded_file(repo_root / FIXTURE_PATH, "proposal-bound golden",
                            MAX_CLOSURE_BYTES)
    if hashlib.sha256(raw).hexdigest() != GOLDEN_SHA256:
        raise ContractError("proposal-bound golden physical SHA-256 drifted")
    closure = decode_closure(raw)
    if canonical_json(golden_closure(), MAX_CLOSURE_BYTES) != raw:
        raise ContractError("proposal-bound golden differs from deterministic fixture")
    return closure
