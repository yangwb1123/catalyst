"""Closed root, entry, and relation shapes for GrantRequestSet v1."""

from __future__ import annotations

import re

from capability_grant_contract.shape import sha256, text, validate_budget
from proposal_bound_grant_request_contract.shape import validate_attestations

from .codec import ContractError, exact_object
from .constants import (
    BINDING_FIELDS, ENTRY_FIELDS, MAX_ENTRIES, RELATION_FIELDS, ROLE_VALUES,
    SET_API, SET_FIELDS, SET_KIND, SET_MODE, SET_PREFIX,
)

_KEY_RE = re.compile(r"[A-Za-z0-9._:@+\-]{16,128}\Z")


def _identity(value: dict[str, object], allow_blank: bool) -> None:
    identifier, digest = value["request_set_id"], value["request_set_sha256"]
    if allow_blank and identifier == digest == "":
        return
    sha256(digest, "request_set_sha256")
    if identifier != f"{SET_PREFIX}{digest}":
        raise ContractError("request_set_id must bind request_set_sha256")


def _bindings(value: object) -> dict[str, object]:
    node = exact_object(value, BINDING_FIELDS, "bindings")
    for field in BINDING_FIELDS - {"source_revision"}:
        sha256(node[field], f"bindings.{field}")
    text(node["source_revision"], "bindings.source_revision")
    return node


def _times(value: dict[str, object]) -> None:
    start, end = value["requested_at_unix_ms"], value["expires_at_unix_ms"]
    if any(type(item) is not int or not 0 <= item <= 2**63 - 1 for item in (start, end)):
        raise ContractError("request-set times must be non-negative signed int64")
    if not start < end or end - start > 300_000:
        raise ContractError("request-set validity must be ordered within five minutes")


def _entries(value: object) -> list[dict[str, object]]:
    if type(value) is not list or not 1 <= len(value) <= MAX_ENTRIES:
        raise ContractError("entries cardinality must be 1..64")
    return [exact_object(item, ENTRY_FIELDS, f"entries[{index}]")
            for index, item in enumerate(value)]


def _matrix(value: object, count: int) -> list[dict[str, object]]:
    if type(value) is not list or len(value) != count:
        raise ContractError("grant_relation_matrix must have one row per entry")
    rows = []
    for index, item in enumerate(value):
        row = exact_object(item, RELATION_FIELDS, f"grant_relation_matrix[{index}]")
        sha256(row["primary_request_sha256"], "primary_request_sha256")
        sha256(row["request_sha256"], "request_sha256")
        if row["request_role"] not in ROLE_VALUES:
            raise ContractError("request_role is outside the closed role vocabulary")
        rows.append(row)
    return rows


def validate_set_shape(value: object, *, allow_blank: bool = False) -> dict[str, object]:
    node = exact_object(value, SET_FIELDS, "GrantRequestSet")
    fixed = {
        "api_version": SET_API, "approval_authentication_state": "not_evaluated",
        "authorization_decision": "none", "budget_evaluation_state": "not_evaluated",
        "canonicalization": "forgeos.canonical-json/v1",
        "final_risk_evaluation_state": "not_evaluated",
        "grant_authentication_state": "not_evaluated", "grant_issuance_state": "not_performed",
        "issuance_phase": "plan_finalization", "kind": SET_KIND, "persistence": "none",
        "policy_evaluation_state": "not_evaluated",
        "proposal_binding_state": "structurally_bound_unauthenticated",
        "request_set_mode": SET_MODE, "requester_authentication_state": "not_evaluated",
        "scope_evaluation_state": "not_evaluated",
        "separation_of_duty_evaluation_state": "not_evaluated",
    }
    if any(node[field] != expected for field, expected in fixed.items()):
        raise ContractError("GrantRequestSet fixed authority-neutral vocabulary drifted")
    _identity(node, allow_blank)
    validate_attestations(node["attestations"])
    _bindings(node["bindings"])
    validate_budget(node["aggregate_budget"], "aggregate_budget")
    entries = _entries(node["entries"])
    _matrix(node["grant_relation_matrix"], len(entries))
    key = node["idempotency_key"]
    if type(key) is not str or _KEY_RE.fullmatch(key) is None:
        raise ContractError("idempotency_key must be 16..128 closed visible ASCII bytes")
    _times(node)
    return node

