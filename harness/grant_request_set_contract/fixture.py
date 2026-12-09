"""Deterministic primary, verifier, and compensation GrantRequestSet fixture."""

from __future__ import annotations

import copy
import hashlib
from pathlib import Path

from capability_grant_contract.canonical import digest as action_digest
from capability_grant_contract.constants import ACTION_DOMAIN
from kernel_decision_contract.transaction import seal_decision_transaction
from proposal_bound_grant_request_contract.fixture import golden_closure
from proposal_bound_grant_request_contract.request import seal_request
from proposal_bound_grant_request_contract.shape import false_attestations

from .codec import ContractError, canonical_json, read_bounded_file
from .constants import (
    BUDGET_FIELDS, CANONICALIZATION, FIXTURE_PATH, MAX_SET_BYTES, SET_API, SET_KIND,
    SET_MODE,
)
from .request_set import decode_request_set, seal_request_set

GOLDEN_SHA256 = "2e92ba76e78767f1d96ff5ebded40349eea5d08838472791368ce7dfbf256886"


def _principal(identifier: str, kind: str = "service") -> dict[str, object]:
    return {"authority_domain": "forgeos.fixture", "principal_id": identifier,
            "principal_type": kind}


def _capability(identifier: str, digit: str) -> dict[str, object]:
    return {"capability_contract_sha256": digit * 64, "capability_id": identifier,
            "capability_version": "1"}


def _action(base: dict[str, object], role: str) -> dict[str, object]:
    action = copy.deepcopy(base)
    sizes = {"primary": 4_096, "verifier": 2_048, "compensation": 1_024}
    action["usage"]["output_bytes"] = sizes[role]
    return action


def _selected(transaction: dict[str, object]) -> dict[str, object]:
    return next(item for item in transaction["options"]
                if item["option_id"] == transaction["selected_option_id"])


def _task(base: dict[str, object], role: str) -> dict[str, object]:
    task = copy.deepcopy(base)
    task["node_id"] = f"node-grant-request-set-{role}"
    task["role"] = role
    task["task_id"] = f"task-grant-request-set-{role}"
    return task


def _transaction(base: dict[str, object], role: str, action: dict[str, object],
                 capability: dict[str, object], actor: dict[str, object],
                 compensation: tuple[dict[str, object], str] | None) -> dict[str, object]:
    transaction = copy.deepcopy(base)
    transaction["decision_transaction_id"] = ""
    transaction["decision_transaction_sha256"] = ""
    transaction["actor"] = actor
    transaction["task_binding"] = _task(base["task_binding"], role)
    transaction["idempotency_key"] = f"grant-request-set-transaction-{role}-v1"
    if role == "verifier":
        transaction["budget"]["timeout_ms"] = 2_000
    selected = _selected(transaction)
    selected["capability"] = copy.deepcopy(capability)
    selected["requested_action_sha256"] = action_digest(ACTION_DOMAIN, action)
    if compensation is None:
        transaction["compensation"] = {"applicability": "not_applicable",
                                        "capability": None,
                                        "requested_action_sha256": None}
    else:
        transaction["compensation"] = {"applicability": "required",
                                        "capability": copy.deepcopy(compensation[0]),
                                        "requested_action_sha256": compensation[1]}
    if role != "primary":
        transaction["verifier"]["principal"] = _principal(f"fixture-{role}-auditor")
    return seal_decision_transaction(transaction)


def _request(base: dict[str, object], role: str, transaction: dict[str, object],
             action: dict[str, object]) -> dict[str, object]:
    request = copy.deepcopy(base)
    request["request_id"] = ""
    request["request_sha256"] = ""
    selected = _selected(transaction)
    request["proposal_ref"] = {
        "decision_transaction_id": transaction["decision_transaction_id"],
        "decision_transaction_sha256": transaction["decision_transaction_sha256"],
    }
    request["requested_action_sha256"] = action_digest(ACTION_DOMAIN, action)
    request["selected_option_id"] = transaction["selected_option_id"]
    request["capability"] = copy.deepcopy(selected["capability"])
    request["subject"] = copy.deepcopy(transaction["actor"])
    request["task_binding"] = copy.deepcopy(transaction["task_binding"])
    request["idempotency_key"] = f"grant-request-set-request-{role}-v1"
    if role == "verifier":
        request["budget"]["timeout_ms"] = 2_000
    return seal_request(request)


def _entries() -> tuple[list[dict[str, object]], dict[str, str]]:
    closure = golden_closure()
    ats, base_request = closure["ats_projection_closure"], closure[
        "proposal_bound_grant_request"]
    base_transaction, base_action = ats["transaction"], ats["requested_action"]
    actions = {role: _action(base_action, role)
               for role in ("primary", "verifier", "compensation")}
    capabilities = {
        "primary": copy.deepcopy(_selected(base_transaction)["capability"]),
        "verifier": copy.deepcopy(base_transaction["verifier"]["capability"]),
        "compensation": _capability("repository-read-compensation", "9"),
    }
    actors = {"primary": copy.deepcopy(base_transaction["actor"]),
              "verifier": copy.deepcopy(base_transaction["verifier"]["principal"]),
              "compensation": _principal("fixture-read-compensator")}
    compensation = (capabilities["compensation"],
                    action_digest(ACTION_DOMAIN, actions["compensation"]))
    transactions = {
        role: _transaction(base_transaction, role, actions[role], capabilities[role],
                           actors[role], compensation if role == "primary" else None)
        for role in actions
    }
    entries = [{"proposal_bound_grant_request": _request(
                    base_request, role, transactions[role], actions[role]),
                "requested_action": actions[role], "transaction": transactions[role]}
               for role in actions]
    entries.sort(key=lambda item: item["proposal_bound_grant_request"]["request_sha256"])
    digests = {role: next(item["proposal_bound_grant_request"]["request_sha256"]
                          for item in entries if item["transaction"] == transactions[role])
               for role in actions}
    return entries, digests


def _aggregate(entries: list[dict[str, object]]) -> dict[str, int]:
    result = {field: sum(item["proposal_bound_grant_request"]["budget"][field]
                         for item in entries) for field in BUDGET_FIELDS}
    if any(value > 2**63 - 1 for value in result.values()):
        raise ContractError("fixture aggregate budget exceeds signed int64")
    return result


def golden_request_set() -> dict[str, object]:
    entries, digests = _entries()
    request = entries[0]["proposal_bound_grant_request"]
    rows = [{"primary_request_sha256": digests["primary"], "request_role": role,
             "request_sha256": digests[role]}
            for role in ("primary", "verifier", "compensation")]
    rows.sort(key=lambda item: (item["primary_request_sha256"], item["request_role"],
                                item["request_sha256"]))
    return seal_request_set({
        "aggregate_budget": _aggregate(entries), "api_version": SET_API,
        "approval_authentication_state": "not_evaluated",
        "attestations": false_attestations(), "authorization_decision": "none",
        "bindings": copy.deepcopy(request["bindings"]),
        "budget_evaluation_state": "not_evaluated", "canonicalization": CANONICALIZATION,
        "entries": entries, "expires_at_unix_ms": request["expires_at_unix_ms"],
        "final_risk_evaluation_state": "not_evaluated",
        "grant_authentication_state": "not_evaluated", "grant_issuance_state": "not_performed",
        "grant_relation_matrix": rows,
        "idempotency_key": "grant-request-set-fixture-v1",
        "issuance_phase": "plan_finalization", "kind": SET_KIND, "persistence": "none",
        "policy_evaluation_state": "not_evaluated",
        "proposal_binding_state": "structurally_bound_unauthenticated",
        "request_set_id": "", "request_set_mode": SET_MODE, "request_set_sha256": "",
        "requested_at_unix_ms": request["requested_at_unix_ms"],
        "requester_authentication_state": "not_evaluated",
        "scope_evaluation_state": "not_evaluated",
        "separation_of_duty_evaluation_state": "not_evaluated",
    })


def load_golden(repo_root: Path) -> dict[str, object]:
    raw = read_bounded_file(repo_root / FIXTURE_PATH, "GrantRequestSet golden", MAX_SET_BYTES)
    if hashlib.sha256(raw).hexdigest() != GOLDEN_SHA256:
        raise ContractError("GrantRequestSet golden physical SHA-256 drifted")
    value = decode_request_set(raw)
    if canonical_json(golden_request_set(), MAX_SET_BYTES) != raw:
        raise ContractError("GrantRequestSet golden differs from deterministic fixture")
    return value

