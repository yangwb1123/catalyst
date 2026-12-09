"""Exact local shapes for proposal-bound GrantRequest v1."""

from __future__ import annotations

import re

from capability_grant_contract.grant import DISTINCTIONS
from capability_grant_contract.scope import validate_scope
from capability_grant_contract.shape import (
    sha256, text, validate_budget, validate_capability, validate_principal,
    validate_task_binding,
)
from kernel_operational_contract.shape import identifier

from .codec import ContractError, canonical_json, exact_object
from .constants import (
    APPROVAL_REF_FIELDS, ATTESTATION_FIELDS, AUTHENTICATION_STATE,
    AUTHORIZATION_DECISION, CANONICALIZATION, MAX_APPROVAL_RECORDS,
    MAX_REQUEST_VALIDITY_MS, MAX_REQUESTED_TTL_MS, PROPOSAL_BINDING_STATE,
    PROPOSAL_REF_FIELDS, REQUEST_API, REQUEST_BINDING_FIELDS, REQUEST_FIELDS,
    REQUEST_KIND, REQUEST_MODE, REQUEST_PREFIX, SEPARATION_FIELDS,
    USAGE_POLICY_FIELDS,
)

_HASH_RE = re.compile(r"[0-9a-f]{64}\Z")
_KEY_RE = re.compile(r"[A-Za-z0-9._:@+\-]{16,128}\Z")


def false_attestations() -> dict[str, bool]:
    return {name: False for name in ATTESTATION_FIELDS}


def validate_attestations(value: object) -> dict[str, object]:
    member = exact_object(value, ATTESTATION_FIELDS, "attestations")
    if any(item is not False for item in member.values()):
        raise ContractError("all twenty-two attestations must remain false")
    return member


def _upstream(label: str, validator, value: object) -> None:
    try:
        validator(value)
    except ValueError as error:
        raise ContractError(f"{label} is invalid: {error}") from error


def _hash(value: object, label: str) -> str:
    if type(value) is not str or _HASH_RE.fullmatch(value) is None:
        raise ContractError(f"{label} must be 64 lowercase hexadecimal characters")
    return value


def _identity(request: dict[str, object], allow_blank: bool) -> None:
    identifier, digest = request["request_id"], request["request_sha256"]
    if allow_blank and identifier == digest == "":
        return
    _hash(digest, "request_sha256")
    if identifier != f"{REQUEST_PREFIX}{digest}":
        raise ContractError("request_id must bind request_sha256")


def _proposal_ref(value: object) -> dict[str, object]:
    member = exact_object(value, PROPOSAL_REF_FIELDS, "proposal_ref")
    digest = _hash(member["decision_transaction_sha256"],
                   "proposal_ref.decision_transaction_sha256")
    if member["decision_transaction_id"] != f"decision-transaction-{digest}":
        raise ContractError("proposal_ref decision_transaction_id must bind its digest")
    return member


def _bindings(value: object) -> dict[str, object]:
    member = exact_object(value, REQUEST_BINDING_FIELDS, "bindings")
    for field in REQUEST_BINDING_FIELDS - {"source_revision"}:
        _hash(member[field], f"bindings.{field}")
    _upstream("bindings.source_revision", lambda item: text(item, "source_revision"),
              member["source_revision"])
    return member


def _approval_refs(value: object) -> list[dict[str, object]]:
    if type(value) is not list or len(value) > MAX_APPROVAL_RECORDS:
        raise ContractError("approval_refs cardinality must be 0..32")
    result = []
    for index, item in enumerate(value):
        member = exact_object(item, APPROVAL_REF_FIELDS, f"approval_refs[{index}]")
        digest = _hash(member["approval_sha256"], f"approval_refs[{index}].approval_sha256")
        if member["approval_id"] != f"approval-record-{digest}":
            raise ContractError("approval_ref identity must bind approval_sha256")
        _upstream("approval_ref authority_domain",
                  lambda child: text(child, "authority_domain"), member["authority_domain"])
        result.append(member)
    encoded = [canonical_json(item) for item in result]
    if encoded != sorted(encoded) or len(encoded) != len(set(encoded)):
        raise ContractError("approval_refs must be strictly canonical-byte sorted and unique")
    return result


def _separation(value: object) -> dict[str, object]:
    member = exact_object(value, SEPARATION_FIELDS, "separation_of_duty")
    _upstream("separation requester",
              lambda child: validate_principal(child, "requester"), member["requester"])
    distinctions = member["required_distinctions"]
    if (type(distinctions) is not list or not 1 <= len(distinctions) <= len(DISTINCTIONS) or
            any(type(item) is not str or item not in DISTINCTIONS for item in distinctions) or
            distinctions != sorted(distinctions) or len(distinctions) != len(set(distinctions))):
        raise ContractError("required_distinctions must be a sorted non-empty closed set")
    return member


def _usage_policy(value: object) -> dict[str, object]:
    member = exact_object(value, USAGE_POLICY_FIELDS, "usage_policy")
    expected = {
        "atomic_reservation_required": True, "concurrent_use": "forbidden",
        "replay": "receipt_only_no_reexecute", "uncertain_effect": "quarantine",
        "usage_ledger_required": True,
    }
    if any(member[field] != expected[field] for field in expected):
        raise ContractError("usage_policy fixed safety fields drifted")
    if member["consumption_mode"] not in {"bounded_calls", "single_use"}:
        raise ContractError("usage_policy consumption_mode is unsupported")
    return member


def _times(request: dict[str, object]) -> None:
    start, end, ttl = (request["requested_at_unix_ms"], request["expires_at_unix_ms"],
                       request["requested_ttl_ms"])
    if any(type(item) is not int or item < 0 or item > 2**63 - 1 for item in (start, end, ttl)):
        raise ContractError("request time fields must be non-negative signed int64 integers")
    if not start < end or end - start > MAX_REQUEST_VALIDITY_MS:
        raise ContractError("request validity must be ordered within five minutes")
    if not 1 <= ttl <= MAX_REQUESTED_TTL_MS:
        raise ContractError("requested_ttl_ms must be within one day")


def validate_request_shape(value: object, *, allow_blank: bool = False) -> dict[str, object]:
    request = exact_object(value, REQUEST_FIELDS, "ProposalBoundGrantRequest")
    constants = {"api_version": REQUEST_API, "canonicalization": CANONICALIZATION,
                 "kind": REQUEST_KIND, "request_mode": REQUEST_MODE,
                 "proposal_binding_state": PROPOSAL_BINDING_STATE,
                 "requester_authentication_state": AUTHENTICATION_STATE,
                 "grant_authentication_state": AUTHENTICATION_STATE,
                 "approval_authentication_state": AUTHENTICATION_STATE,
                 "authorization_decision": AUTHORIZATION_DECISION,
                 "issuance_phase": "plan_finalization"}
    if any(request[field] != expected for field, expected in constants.items()):
        raise ContractError("proposal-bound request fixed vocabulary drifted")
    _identity(request, allow_blank)
    validate_attestations(request["attestations"])
    _proposal_ref(request["proposal_ref"])
    _hash(request["requested_action_sha256"], "requested_action_sha256")
    for label, validator in (
        ("subject", lambda item: validate_principal(item, "subject")),
        ("task_binding", validate_task_binding), ("capability", validate_capability),
        ("scope", validate_scope), ("budget", validate_budget),
    ):
        _upstream(label, validator, request[label])
    _bindings(request["bindings"])
    _approval_refs(request["approval_refs"])
    _separation(request["separation_of_duty"])
    _usage_policy(request["usage_policy"])
    for field in ("selected_option_id", "idempotency_key"):
        if type(request[field]) is not str:
            raise ContractError(f"{field} must be text")
    if _KEY_RE.fullmatch(request["idempotency_key"]) is None:
        raise ContractError("idempotency_key must be 16..128 closed visible ASCII bytes")
    _upstream("selected_option_id", lambda item: identifier(item, "selected_option_id"),
              request["selected_option_id"])
    _times(request)
    return request
