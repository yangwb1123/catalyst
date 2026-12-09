"""Exact pre-issuance entry, cohort, budget, and matrix relations."""

from __future__ import annotations

from capability_grant_contract.canonical import digest as action_digest
from capability_grant_contract.constants import ACTION_DOMAIN, MAX_REQUEST_BYTES
from capability_grant_contract.scope import scope_relation, validate_requested_action
from kernel_decision_contract.constants import MAX_TRANSACTION_BYTES
from kernel_decision_contract.transaction import validate_decision_transaction
from proposal_bound_grant_request_contract.constants import MAX_REQUEST_BYTES as MAX_PROPOSAL_BYTES
from proposal_bound_grant_request_contract.request import validate_request

from .codec import ContractError, bounded_deepcopy, canonical_json
from .constants import (
    BUDGET_FIELDS, COHORT_TASK_FIELDS, COMMON_BINDING_FIELDS, USAGE_PAIRS,
)
from .matrix import validate_matrix


def _upstream(label: str, validator, value: object, maximum: int) -> dict[str, object]:
    try:
        checked = validator(value)
    except ValueError as error:
        raise ContractError(f"{label} is invalid: {error}") from error
    return bounded_deepcopy(checked, maximum)


def _selected(transaction: dict[str, object]) -> dict[str, object]:
    return next(item for item in transaction["options"]
                if item["option_id"] == transaction["selected_option_id"])


def _at_or_below(left: dict[str, object], right: dict[str, object]) -> bool:
    return all(left[field] <= right[field] for field in BUDGET_FIELDS)


def _usage_at_or_below(usage: dict[str, object], budget: dict[str, object]) -> bool:
    return all(usage[usage_field] <= budget[budget_field]
               for budget_field, usage_field in USAGE_PAIRS)


def _validate_entry_relations(entry: dict[str, object]) -> None:
    request, transaction, action = (entry["proposal_bound_grant_request"],
                                    entry["transaction"], entry["requested_action"])
    selected = _selected(transaction)
    proposal_ref = {"decision_transaction_id": transaction["decision_transaction_id"],
                    "decision_transaction_sha256": transaction["decision_transaction_sha256"]}
    if request["proposal_ref"] != proposal_ref:
        raise ContractError("request proposal_ref differs from DecisionTransaction")
    expected = action_digest(ACTION_DOMAIN, action)
    if request["requested_action_sha256"] != expected or selected[
            "requested_action_sha256"] != expected:
        raise ContractError("request, option, and RequestedAction digests differ")
    comparisons = ((request["selected_option_id"], transaction["selected_option_id"]),
                   (request["capability"], selected["capability"]),
                   (request["subject"], transaction["actor"]),
                   (request["task_binding"], transaction["task_binding"]))
    if any(left != right for left, right in comparisons):
        raise ContractError("request and DecisionTransaction selected declarations differ")
    if any(request["bindings"][field] != transaction["bindings"][field]
           for field in COMMON_BINDING_FIELDS):
        raise ContractError("request and DecisionTransaction common bindings differ")
    if not _at_or_below(transaction["budget"], request["budget"]):
        raise ContractError("DecisionTransaction budget exceeds request ceiling")
    if action["effect_id"] != request["scope"]["effect_id"]:
        raise ContractError("RequestedAction effect differs from request scope")
    if scope_relation(request["scope"], action) != "covered_by_declaration":
        raise ContractError("RequestedAction is outside request scope")
    if not (_usage_at_or_below(action["usage"], transaction["budget"]) and
            _usage_at_or_below(action["usage"], request["budget"])):
        raise ContractError("RequestedAction usage exceeds transaction or request budget")


def _checked_entry(value: dict[str, object]) -> dict[str, object]:
    request = _upstream("ProposalBoundGrantRequest", validate_request,
                        value["proposal_bound_grant_request"], MAX_PROPOSAL_BYTES)
    transaction = _upstream("DecisionTransaction", validate_decision_transaction,
                            value["transaction"], MAX_TRANSACTION_BYTES)
    action = _upstream("RequestedAction", validate_requested_action,
                       value["requested_action"], MAX_REQUEST_BYTES)
    result = {"proposal_bound_grant_request": request, "requested_action": action,
              "transaction": transaction}
    _validate_entry_relations(result)
    return result


def _aggregate(entries: list[dict[str, object]]) -> dict[str, int]:
    result = {field: sum(item["proposal_bound_grant_request"]["budget"][field]
                         for item in entries) for field in BUDGET_FIELDS}
    if any(value > 2**63 - 1 for value in result.values()):
        raise ContractError("aggregate budget sum exceeds signed int64")
    return result


def _cohort(root: dict[str, object], entries: list[dict[str, object]]) -> None:
    first = entries[0]["proposal_bound_grant_request"]
    for entry in entries:
        request = entry["proposal_bound_grant_request"]
        if request["bindings"] != root["bindings"]:
            raise ContractError("every request must copy the request-set bindings")
        if (request["requested_at_unix_ms"] != root["requested_at_unix_ms"] or
                request["expires_at_unix_ms"] != root["expires_at_unix_ms"]):
            raise ContractError("every request must copy the request-set window")
        if any(request["task_binding"][field] != first["task_binding"][field]
               for field in COHORT_TASK_FIELDS):
            raise ContractError("request cohort run/change/project/environment differs")


def validate_relations(root: dict[str, object]) -> list[dict[str, object]]:
    entries = [_checked_entry(item) for item in root["entries"]]
    request_ids = [item["proposal_bound_grant_request"]["request_sha256"]
                   for item in entries]
    if request_ids != sorted(request_ids) or len(request_ids) != len(set(request_ids)):
        raise ContractError("entries must be strictly request_sha256-sorted and unique")
    for field in ("decision_transaction_sha256", "idempotency_key"):
        values = [item["transaction"][field] for item in entries]
        if len(values) != len(set(values)):
            raise ContractError(f"entries contain duplicate transaction {field}")
    request_keys = [item["proposal_bound_grant_request"]["idempotency_key"]
                    for item in entries]
    if len(request_keys) != len(set(request_keys)):
        raise ContractError("entries contain duplicate request idempotency_key")
    if root["aggregate_budget"] != _aggregate(entries):
        raise ContractError("aggregate_budget must equal the component-wise request sum")
    _cohort(root, entries)
    validate_matrix(entries, root["grant_relation_matrix"])
    canonical_json(entries)
    return entries

