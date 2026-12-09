"""Caller-supplied closure for proposal-bound GrantRequest v1."""

from __future__ import annotations

import hashlib

from .codec import (
    ContractError, bounded_deepcopy, canonical_json, decode_canonical_json, exact_object,
)
from .constants import (
    CANONICALIZATION, CLOSURE_API, CLOSURE_DOMAIN, CLOSURE_FIELDS, CLOSURE_KIND,
    CLOSURE_PREFIX, MAX_APPROVAL_RECORDS, MAX_CLOSURE_BYTES, SUCCESS_MARKER,
)
from .relations import (
    approval_envelope_digests, grant_envelope_digest, validate_request_relations,
)
from .shape import false_attestations, validate_attestations


def _hash(value: object, label: str) -> str:
    if (type(value) is not str or len(value) != 64 or
            any(character not in "0123456789abcdef" for character in value)):
        raise ContractError(f"{label} must be 64 lowercase hexadecimal characters")
    return value


def _identity(closure: dict[str, object], allow_blank: bool) -> None:
    identifier, digest = closure["closure_id"], closure["closure_sha256"]
    if allow_blank and identifier == digest == "":
        return
    _hash(digest, "closure_sha256")
    if identifier != f"{CLOSURE_PREFIX}{digest}":
        raise ContractError("closure_id must bind closure_sha256")


def _local_shape(value: object, *, allow_blank: bool = False,
                 ignore_identity: bool = False) -> dict[str, object]:
    closure = exact_object(value, CLOSURE_FIELDS, "proposal binding closure")
    constants = {"api_version": CLOSURE_API, "canonicalization": CANONICALIZATION,
                 "kind": CLOSURE_KIND, "result": SUCCESS_MARKER}
    if any(closure[field] != expected for field, expected in constants.items()):
        raise ContractError("proposal binding closure fixed vocabulary drifted")
    if not ignore_identity:
        _identity(closure, allow_blank)
    validate_attestations(closure["attestations"])
    _hash(closure["grant_envelope_sha256"], "grant_envelope_sha256")
    approvals = closure["approval_envelope_sha256s"]
    if type(approvals) is not list or len(approvals) > MAX_APPROVAL_RECORDS:
        raise ContractError("approval_envelope_sha256s cardinality must be 0..32")
    for index, digest in enumerate(approvals):
        _hash(digest, f"approval_envelope_sha256s[{index}]")
    canonical_json(closure, MAX_CLOSURE_BYTES)
    return closure


def _validate_components(value: object, *, allow_blank: bool = False,
                         ignore_identity: bool = False) -> dict[str, object]:
    closure = _local_shape(
        value, allow_blank=allow_blank, ignore_identity=ignore_identity)
    ats = closure["ats_projection_closure"]
    validate_request_relations(ats, closure["proposal_bound_grant_request"])
    expected_grant = grant_envelope_digest(ats["capability_grant"])
    if closure["grant_envelope_sha256"] != expected_grant:
        raise ContractError("grant_envelope_sha256 does not bind the complete Grant")
    expected_approvals = approval_envelope_digests(ats["approval_records"])
    if closure["approval_envelope_sha256s"] != expected_approvals:
        raise ContractError("approval envelope digests do not bind the ordered records")
    if closure["attestations"] != closure["proposal_bound_grant_request"]["attestations"]:
        raise ContractError("closure attestations must exactly copy request attestations")
    return closure


def _blanked(value: object) -> dict[str, object]:
    exact_object(value, CLOSURE_FIELDS, "closure digest input")
    closure = bounded_deepcopy(value, MAX_CLOSURE_BYTES)
    closure["closure_id"], closure["closure_sha256"] = "", ""
    return closure


def closure_digest(value: object) -> str:
    closure = _validate_components(value, ignore_identity=True)
    raw = canonical_json(_blanked(closure), MAX_CLOSURE_BYTES)
    return hashlib.sha256(CLOSURE_DOMAIN + raw).hexdigest()


def validate_closure(value: object) -> dict[str, object]:
    closure = _validate_components(value)
    if closure["closure_sha256"] != closure_digest(closure):
        raise ContractError("closure_sha256 does not match the canonical preimage")
    return closure


def seal_closure(value: object) -> dict[str, object]:
    if (type(value) is not dict or value.get("closure_id") != "" or
            value.get("closure_sha256") != ""):
        raise ContractError("sealing a closure requires blank identity fields")
    closure = bounded_deepcopy(
        _validate_components(value, allow_blank=True), MAX_CLOSURE_BYTES)
    digest = closure_digest(closure)
    closure["closure_id"] = f"{CLOSURE_PREFIX}{digest}"
    closure["closure_sha256"] = digest
    return validate_closure(closure)


def derive_closure(ats_closure: object, request: object) -> dict[str, object]:
    checked_request = validate_request_relations(ats_closure, request)
    ats = bounded_deepcopy(ats_closure, MAX_CLOSURE_BYTES)
    candidate = {
        "api_version": CLOSURE_API,
        "approval_envelope_sha256s": approval_envelope_digests(ats["approval_records"]),
        "ats_projection_closure": ats, "attestations": false_attestations(),
        "canonicalization": CANONICALIZATION, "closure_id": "", "closure_sha256": "",
        "grant_envelope_sha256": grant_envelope_digest(ats["capability_grant"]),
        "kind": CLOSURE_KIND,
        "proposal_bound_grant_request": bounded_deepcopy(checked_request, MAX_CLOSURE_BYTES),
        "result": SUCCESS_MARKER,
    }
    return seal_closure(candidate)


def decode_closure(raw: bytes) -> dict[str, object]:
    return validate_closure(decode_canonical_json(raw, MAX_CLOSURE_BYTES))
