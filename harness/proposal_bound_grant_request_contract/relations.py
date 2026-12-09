"""Exact proposal, request, Grant, action, and Approval structural relations."""

from __future__ import annotations

import hashlib

from approval_record_contract.constants import MAX_RECORD_BYTES
from approval_record_contract.record import validate_record
from authorized_transaction_spec_contract import validate_projection_closure
from authorized_transaction_spec_contract.constants import (
    MAX_CLOSURE_BYTES as ATS_MAX_CLOSURE_BYTES,
)
from capability_grant_contract.constants import MAX_GRANT_BYTES
from capability_grant_contract.grant import validate_grant

from .codec import ContractError, bounded_deepcopy, canonical_json
from .constants import (
    APPROVAL_BINDING_FIELDS, APPROVAL_ENVELOPE_DOMAIN, AUTHENTICATION_STATE,
    AUTHORIZATION_DECISION, CANONICALIZATION, GRANT_ENVELOPE_DOMAIN,
    MAX_APPROVAL_RECORDS, PROPOSAL_ARTIFACT_KIND, PROPOSAL_BINDING_STATE, REQUEST_API,
    REQUEST_KIND, REQUEST_MODE,
)
from .request import seal_request, validate_request
from .shape import false_attestations


def _validated_closure(value: object) -> dict[str, object]:
    try:
        closure = validate_projection_closure(value)
    except ValueError as error:
        raise ContractError(f"ATS projection closure is invalid: {error}") from error
    return bounded_deepcopy(closure, ATS_MAX_CLOSURE_BYTES)


def _selected_option(transaction: dict[str, object]) -> dict[str, object]:
    selected = transaction["selected_option_id"]
    return next(item for item in transaction["options"] if item["option_id"] == selected)


def _request_bindings(grant: dict[str, object]) -> dict[str, object]:
    fields = (
        "context_sha256", "impact_sha256", "plan_sha256", "policy_sha256",
        "risk_sha256", "source_revision", "source_tree_sha256",
    )
    return {field: bounded_deepcopy(grant["bindings"][field], MAX_GRANT_BYTES)
            for field in fields}


def _proposal_artifact(transaction: dict[str, object]) -> dict[str, object]:
    return {
        "artifact_kind": PROPOSAL_ARTIFACT_KIND,
        "artifact_ref": transaction["decision_transaction_id"],
        "artifact_sha256": transaction["decision_transaction_sha256"],
    }


def _validate_approval_profile(closure: dict[str, object],
                               request: dict[str, object]) -> None:
    transaction = closure["transaction"]
    expected_artifacts = [_proposal_artifact(transaction)]
    task, effect = request["task_binding"], request["scope"]["effect_id"]
    for record in closure["approval_records"]:
        if record["decision"] != "approve" or record["subject"] != request["subject"]:
            raise ContractError("ApprovalRecord must declare approval for the request subject")
        if record["bindings"]["artifacts"] != expected_artifacts:
            raise ContractError("ApprovalRecord must bind the exact DecisionTransaction proposal")
        if any(record["bindings"][field] != request["bindings"][field]
               for field in APPROVAL_BINDING_FIELDS):
            raise ContractError("ApprovalRecord bindings differ from the proposal-bound request")
        scope = record["scope"]
        expected = {"change_id": task["change_id"], "effect_id": effect,
                    "environment_class": task["environment_class"],
                    "environment_id": task["environment_id"], "gate_id": None,
                    "project_id": task["project_id"], "scope_type": "effect"}
        if any(scope[field] != value for field, value in expected.items()):
            raise ContractError("ApprovalRecord scope differs from the proposal-bound request")


def _candidate(closure: dict[str, object], *, requested_at_unix_ms: int,
               expires_at_unix_ms: int, requested_ttl_ms: int,
               idempotency_key: str) -> dict[str, object]:
    transaction, grant = closure["transaction"], closure["capability_grant"]
    selected = _selected_option(transaction)
    return {
        "api_version": REQUEST_API, "approval_authentication_state": AUTHENTICATION_STATE,
        "approval_refs": bounded_deepcopy(grant["approval_refs"], MAX_GRANT_BYTES),
        "attestations": false_attestations(),
        "authorization_decision": AUTHORIZATION_DECISION,
        "bindings": _request_bindings(grant),
        "budget": bounded_deepcopy(grant["budget"], MAX_GRANT_BYTES),
        "canonicalization": CANONICALIZATION,
        "capability": bounded_deepcopy(grant["capability"], MAX_GRANT_BYTES),
        "expires_at_unix_ms": expires_at_unix_ms,
        "grant_authentication_state": AUTHENTICATION_STATE,
        "idempotency_key": idempotency_key, "issuance_phase": "plan_finalization",
        "kind": REQUEST_KIND, "proposal_binding_state": PROPOSAL_BINDING_STATE,
        "proposal_ref": {"decision_transaction_id": transaction["decision_transaction_id"],
                         "decision_transaction_sha256": transaction["decision_transaction_sha256"]},
        "request_id": "", "request_mode": REQUEST_MODE, "request_sha256": "",
        "requested_action_sha256": selected["requested_action_sha256"],
        "requested_at_unix_ms": requested_at_unix_ms,
        "requested_ttl_ms": requested_ttl_ms,
        "requester_authentication_state": AUTHENTICATION_STATE,
        "scope": bounded_deepcopy(grant["scope"], MAX_GRANT_BYTES),
        "selected_option_id": transaction["selected_option_id"],
        "separation_of_duty": bounded_deepcopy(grant["separation_of_duty"], MAX_GRANT_BYTES),
        "subject": bounded_deepcopy(grant["subject"], MAX_GRANT_BYTES),
        "task_binding": bounded_deepcopy(grant["task_binding"], MAX_GRANT_BYTES),
        "usage_policy": bounded_deepcopy(grant["usage_policy"], MAX_GRANT_BYTES),
    }


def derive_request(ats_closure: object, *, requested_at_unix_ms: int,
                   expires_at_unix_ms: int, requested_ttl_ms: int,
                   idempotency_key: str) -> dict[str, object]:
    closure = _validated_closure(ats_closure)
    candidate = _candidate(
        closure, requested_at_unix_ms=requested_at_unix_ms,
        expires_at_unix_ms=expires_at_unix_ms, requested_ttl_ms=requested_ttl_ms,
        idempotency_key=idempotency_key)
    request = seal_request(candidate)
    _validate_approval_profile(closure, request)
    return request


def validate_request_relations(ats_closure: object, request_value: object) -> dict[str, object]:
    closure, request = _validated_closure(ats_closure), validate_request(request_value)
    expected = derive_request(
        closure, requested_at_unix_ms=request["requested_at_unix_ms"],
        expires_at_unix_ms=request["expires_at_unix_ms"],
        requested_ttl_ms=request["requested_ttl_ms"],
        idempotency_key=request["idempotency_key"])
    if canonical_json(expected) != canonical_json(request):
        raise ContractError("request is not the exact deterministic proposal projection")
    grant = closure["capability_grant"]
    if grant["bindings"]["grant_request_sha256"] != request["request_sha256"]:
        raise ContractError("CapabilityGrant does not bind the exact request digest")
    _validate_grant_validity(grant, request)
    return request


def _validate_grant_validity(grant: dict[str, object], request: dict[str, object]) -> None:
    validity = grant["validity"]
    issued, ends = validity["issued_at_unix_ms"], validity["expires_at_unix_ms"]
    if not request["requested_at_unix_ms"] <= issued < request["expires_at_unix_ms"]:
        raise ContractError("Grant issuance time is outside request validity")
    if ends - issued > request["requested_ttl_ms"]:
        raise ContractError("Grant validity exceeds requested_ttl_ms")


def grant_envelope_digest(value: object) -> str:
    try:
        grant = validate_grant(value)
    except ValueError as error:
        raise ContractError(f"CapabilityGrant is invalid: {error}") from error
    return hashlib.sha256(GRANT_ENVELOPE_DOMAIN + canonical_json(
        grant, MAX_GRANT_BYTES)).hexdigest()


def approval_envelope_digests(values: object) -> list[str]:
    if type(values) is not list:
        raise ContractError("approval_records must be an array")
    if len(values) > MAX_APPROVAL_RECORDS:
        raise ContractError("approval_records cardinality must be 0..32")
    result = []
    for index, value in enumerate(values):
        try:
            record = validate_record(value)
        except ValueError as error:
            raise ContractError(f"ApprovalRecord[{index}] is invalid: {error}") from error
        raw = canonical_json(record, MAX_RECORD_BYTES)
        result.append(hashlib.sha256(APPROVAL_ENVELOPE_DOMAIN + raw).hexdigest())
    return result
