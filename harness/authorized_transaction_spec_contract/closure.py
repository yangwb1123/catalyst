"""Outer structural closure for the unsigned ATS projection."""

from __future__ import annotations

import hashlib
import re

from .codec import (
    ContractError, bounded_deepcopy, canonical_json, decode_canonical_json,
    exact_object,
)
from .constants import (
    CANONICALIZATION, CLOSURE_API, CLOSURE_DOMAIN, CLOSURE_FIELDS,
    CLOSURE_KIND, CLOSURE_PREFIX, MAX_CLOSURE_BYTES, SUCCESS_MARKER,
)
from .projection import (
    _derive_checked, _validate_unsigned_projection_local, false_attestations,
)
from .relations import validate_inputs
from .shape import validate_attestations

_HASH_RE = re.compile(r"[0-9a-f]{64}\Z")


def _identity(closure: dict[str, object], allow_blank: bool) -> None:
    identifier, digest = closure["closure_id"], closure["closure_sha256"]
    if allow_blank and identifier == digest == "":
        return
    if type(digest) is not str or _HASH_RE.fullmatch(digest) is None:
        raise ContractError("closure_sha256 must be 64 lowercase hexadecimal characters")
    if identifier != f"{CLOSURE_PREFIX}{digest}":
        raise ContractError("closure_id must bind closure_sha256")


def _local_shape(value: object, *, allow_blank: bool = False,
                 ignore_identity: bool = False) -> dict[str, object]:
    closure = exact_object(value, CLOSURE_FIELDS, "projection closure")
    constants = {
        "api_version": CLOSURE_API, "canonicalization": CANONICALIZATION,
        "kind": CLOSURE_KIND, "result": SUCCESS_MARKER,
    }
    if any(closure[field] != expected for field, expected in constants.items()):
        raise ContractError("projection closure fixed vocabulary drifted")
    if type(closure["closure_id"]) is not str or type(closure["closure_sha256"]) is not str:
        raise ContractError("projection closure identity fields must be strings")
    if not ignore_identity:
        _identity(closure, allow_blank)
    validate_attestations(closure["attestations"])
    canonical_json(closure, MAX_CLOSURE_BYTES)
    return closure


def _validate_components(value: object, *, allow_blank: bool = False,
                         ignore_identity: bool = False) -> dict[str, object]:
    closure = _local_shape(
        value, allow_blank=allow_blank, ignore_identity=ignore_identity)
    transaction, grant, action, approvals = validate_inputs(
        closure["transaction"], closure["capability_grant"],
        closure["requested_action"], closure["approval_records"])
    supplied = _validate_unsigned_projection_local(closure["unsigned_spec"])
    expected = _derive_checked(transaction, grant)
    supplied_raw = canonical_json(supplied, MAX_CLOSURE_BYTES)
    expected_raw = canonical_json(expected, MAX_CLOSURE_BYTES)
    if supplied_raw != expected_raw:
        raise ContractError("unsigned_spec is not the exact deterministic projection")
    if closure["attestations"] != transaction["attestations"]:
        raise ContractError("closure attestations must exactly copy transaction attestations")
    return closure


def _blanked(value: object) -> dict[str, object]:
    exact_object(value, CLOSURE_FIELDS, "closure digest input")
    result = bounded_deepcopy(value, MAX_CLOSURE_BYTES)
    result["closure_id"], result["closure_sha256"] = "", ""
    return result


def projection_closure_digest(value: object) -> str:
    closure = _validate_components(value, ignore_identity=True)
    raw = canonical_json(_blanked(closure), MAX_CLOSURE_BYTES)
    return hashlib.sha256(CLOSURE_DOMAIN + raw).hexdigest()


def validate_projection_closure(value: object) -> dict[str, object]:
    closure = _validate_components(value)
    if closure["closure_sha256"] != projection_closure_digest(closure):
        raise ContractError("closure_sha256 does not match the canonical preimage")
    return closure


def seal_projection_closure(value: object) -> dict[str, object]:
    blank = (type(value) is dict and value.get("closure_id") == "" and
             value.get("closure_sha256") == "")
    if not blank:
        raise ContractError("sealing a projection closure requires blank identity")
    closure = bounded_deepcopy(
        _validate_components(value, allow_blank=True), MAX_CLOSURE_BYTES)
    raw = canonical_json(closure, MAX_CLOSURE_BYTES)
    digest = hashlib.sha256(CLOSURE_DOMAIN + raw).hexdigest()
    closure["closure_id"] = f"{CLOSURE_PREFIX}{digest}"
    closure["closure_sha256"] = digest
    return validate_projection_closure(closure)


def derive_projection_closure(transaction: object, grant: object,
                              requested_action: object,
                              approval_records: object) -> dict[str, object]:
    checked = validate_inputs(transaction, grant, requested_action, approval_records)
    checked_transaction, checked_grant, checked_action, checked_approvals = checked
    spec = _derive_checked(checked_transaction, checked_grant)
    candidate = {
        "api_version": CLOSURE_API,
        "approval_records": checked_approvals,
        "attestations": false_attestations(),
        "canonicalization": CANONICALIZATION,
        "capability_grant": checked_grant,
        "closure_id": "",
        "closure_sha256": "",
        "kind": CLOSURE_KIND,
        "requested_action": checked_action,
        "result": SUCCESS_MARKER,
        "transaction": checked_transaction,
        "unsigned_spec": spec,
    }
    return seal_projection_closure(candidate)


def decode_projection_closure(raw: bytes) -> dict[str, object]:
    return validate_projection_closure(
        decode_canonical_json(raw, MAX_CLOSURE_BYTES))
