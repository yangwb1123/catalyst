"""Declared-only upstream validation and exact cross-contract relations."""

from __future__ import annotations

from approval_record_contract.record import approval_ref, validate_record
from approval_record_contract.constants import MAX_RECORD_BYTES
from capability_grant_contract.canonical import digest as grant_digest
from capability_grant_contract.constants import ACTION_DOMAIN, MAX_GRANT_BYTES
from capability_grant_contract.grant import validate_grant
from capability_grant_contract.scope import scope_relation, validate_requested_action
from kernel_decision_contract.constants import MAX_TRANSACTION_BYTES
from kernel_decision_contract.transaction import validate_decision_transaction

from .codec import ContractError, bounded_deepcopy, measure_json
from .constants import (
    BUDGET_USAGE_PAIRS, COMMON_BINDING_FIELDS, MAX_APPROVAL_RECORDS,
    MAX_REQUESTED_ACTION_BYTES,
)


def _upstream(label: str, validator, value: object, maximum: int) -> dict[str, object]:
    measure_json(value, maximum)
    try:
        validated = validator(value)
    except ValueError as error:
        raise ContractError(f"{label} is invalid: {error}") from error
    return bounded_deepcopy(validated, maximum)


def validated_transaction(value: object) -> dict[str, object]:
    return _upstream("DecisionTransaction", validate_decision_transaction,
                     value, MAX_TRANSACTION_BYTES)


def validated_grant(value: object) -> dict[str, object]:
    return _upstream("CapabilityGrant", validate_grant, value, MAX_GRANT_BYTES)


def validated_requested_action(value: object) -> dict[str, object]:
    return _upstream("RequestedAction", validate_requested_action, value,
                     MAX_REQUESTED_ACTION_BYTES)


def validated_approval_records(value: object) -> list[dict[str, object]]:
    if type(value) is not list or len(value) > MAX_APPROVAL_RECORDS:
        raise ContractError("approval_records cardinality must be 0..32")
    records = []
    for index, item in enumerate(value):
        records.append(_upstream(
            f"ApprovalRecord[{index}]", validate_record, item, MAX_RECORD_BYTES))
    return records


def project_grant_ref(grant: dict[str, object]) -> dict[str, object]:
    issuer = grant["authority_proof"]["issuer"]
    return {
        "authority_domain": issuer["authority_domain"],
        "grant_id": grant["grant_id"],
        "grant_sha256": grant["grant_sha256"],
    }


def _project_approval_refs(records: list[dict[str, object]]) -> list[dict[str, object]]:
    try:
        return [approval_ref(record) for record in records]
    except ValueError as error:
        raise ContractError(f"ApprovalRecord reference projection failed: {error}") from error


def validate_approval_resolution(grant: dict[str, object],
                                 records: list[dict[str, object]]) -> None:
    projected = _project_approval_refs(records)
    if projected != grant["approval_refs"]:
        raise ContractError(
            "approval_records must exactly and in order resolve Grant approval_refs")


def project_approval_policy(grant: dict[str, object]) -> dict[str, object]:
    refs = bounded_deepcopy(grant["approval_refs"], MAX_GRANT_BYTES)
    domains = sorted({item["authority_domain"] for item in refs},
                     key=lambda item: item.encode("utf-8"))
    return {
        "authority_domains": domains,
        "policy_state": "not_evaluated",
        "record_refs": refs,
        "required_threshold": None,
        "separation_of_duties_proof": None,
    }


def _selected_option(transaction: dict[str, object]) -> dict[str, object]:
    selected = transaction["selected_option_id"]
    for option in transaction["options"]:
        if option["option_id"] == selected:
            return option
    raise ContractError("selected_option_id does not resolve after upstream validation")


def _budget_at_or_below(left: dict[str, object], right: dict[str, object]) -> bool:
    return all(left[field] <= right[field] for field, _ in BUDGET_USAGE_PAIRS)


def _usage_at_or_below(usage: dict[str, object], budget: dict[str, object]) -> bool:
    return all(usage[usage_field] <= budget[budget_field]
               for budget_field, usage_field in BUDGET_USAGE_PAIRS)


def validate_transaction_grant_relations(transaction: dict[str, object],
                                         grant: dict[str, object]) -> None:
    selected = _selected_option(transaction)
    if selected["capability"] != grant["capability"]:
        raise ContractError("selected option capability differs from Grant capability")
    if transaction["actor"] != grant["subject"]:
        raise ContractError("DecisionTransaction actor differs from Grant subject")
    if transaction["task_binding"] != grant["task_binding"]:
        raise ContractError("DecisionTransaction task binding differs from Grant task binding")
    for field in COMMON_BINDING_FIELDS:
        if transaction["bindings"][field] != grant["bindings"][field]:
            raise ContractError(f"DecisionTransaction and Grant {field} differ")
    if not _budget_at_or_below(transaction["budget"], grant["budget"]):
        raise ContractError("DecisionTransaction budget exceeds the Grant ceiling")


def validate_requested_action_relations(transaction: dict[str, object],
                                        grant: dict[str, object],
                                        action: dict[str, object]) -> None:
    selected = _selected_option(transaction)
    action_sha256 = grant_digest(ACTION_DOMAIN, action)
    if selected["requested_action_sha256"] != action_sha256:
        raise ContractError("RequestedAction digest differs from selected option")
    if action["effect_id"] != grant["scope"]["effect_id"]:
        raise ContractError("RequestedAction effect differs from Grant scope")
    if scope_relation(grant["scope"], action) != "covered_by_declaration":
        raise ContractError("RequestedAction is not covered by the Grant declaration")
    if not _usage_at_or_below(action["usage"], grant["budget"]):
        raise ContractError("RequestedAction usage exceeds the Grant ceiling")
    if not _usage_at_or_below(action["usage"], transaction["budget"]):
        raise ContractError("RequestedAction usage exceeds the transaction budget")


def validate_inputs(transaction: object, grant: object, action: object,
                    approvals: object) -> tuple[dict, dict, dict, list[dict]]:
    checked_transaction = validated_transaction(transaction)
    checked_grant = validated_grant(grant)
    checked_action = validated_requested_action(action)
    checked_approvals = validated_approval_records(approvals)
    if checked_transaction["compensation"]["applicability"] != "not_applicable":
        raise ContractError("required compensation is unavailable in projection v1")
    validate_transaction_grant_relations(checked_transaction, checked_grant)
    validate_requested_action_relations(checked_transaction, checked_grant, checked_action)
    validate_approval_resolution(checked_grant, checked_approvals)
    return checked_transaction, checked_grant, checked_action, checked_approvals
