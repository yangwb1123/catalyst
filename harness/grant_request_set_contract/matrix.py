"""GrantRequestSet caller-declared primary, verifier, and compensation relations."""

from __future__ import annotations

from .codec import ContractError


def _selected(transaction: dict[str, object]) -> dict[str, object]:
    return next(item for item in transaction["options"]
                if item["option_id"] == transaction["selected_option_id"])


def _rows_by_primary(rows: list[dict[str, object]]) -> dict[str, list[dict[str, object]]]:
    result: dict[str, list[dict[str, object]]] = {}
    for row in rows:
        result.setdefault(row["primary_request_sha256"], []).append(row)
    return result


def _verifier_relation(primary: dict[str, object], support: dict[str, object]) -> None:
    declaration = primary["transaction"]["verifier"]
    transaction, request, action = (support["transaction"],
                                    support["proposal_bound_grant_request"],
                                    support["requested_action"])
    if _selected(transaction)["capability"] != declaration["capability"]:
        raise ContractError("verifier request capability differs from primary declaration")
    if request["subject"] != declaration["principal"]:
        raise ContractError("verifier request subject differs from primary declaration")
    timeouts = (action["usage"]["timeout_ms"], request["budget"]["timeout_ms"],
                transaction["budget"]["timeout_ms"])
    if any(value > declaration["timeout_ms"] for value in timeouts):
        raise ContractError("verifier action or budget timeout exceeds primary declaration")


def _compensation_relation(primary: dict[str, object], support: dict[str, object]) -> None:
    declaration = primary["transaction"]["compensation"]
    transaction = support["transaction"]
    if _selected(transaction)["capability"] != declaration["capability"]:
        raise ContractError("compensation capability differs from primary declaration")
    if support["proposal_bound_grant_request"]["requested_action_sha256"] != (
            declaration["requested_action_sha256"]):
        raise ContractError("compensation action differs from primary declaration")


def _validate_group(primary_sha: str, rows: list[dict[str, object]],
                    entries: dict[str, dict[str, object]]) -> None:
    roles = {role: [row for row in rows if row["request_role"] == role]
             for role in ("primary", "verifier", "compensation")}
    if len(roles["primary"]) != 1 or roles["primary"][0]["request_sha256"] != primary_sha:
        raise ContractError("each primary relation must self-reference exactly once")
    if len(roles["verifier"]) != 1 or len(roles["compensation"]) > 1:
        raise ContractError("each primary needs one verifier and at most one compensation")
    primary = entries[primary_sha]
    _verifier_relation(primary, entries[roles["verifier"][0]["request_sha256"]])
    required = primary["transaction"]["compensation"]["applicability"] == "required"
    if required != (len(roles["compensation"]) == 1):
        raise ContractError("compensation relation must exactly follow primary applicability")
    if required:
        _compensation_relation(primary, entries[roles["compensation"][0]["request_sha256"]])
    for role in ("verifier", "compensation"):
        for row in roles[role]:
            if entries[row["request_sha256"]]["transaction"]["compensation"][
                    "applicability"] != "not_applicable":
                raise ContractError("support requests cannot recursively require compensation")


def validate_matrix(entries: list[dict[str, object]], rows: list[dict[str, object]]) -> None:
    by_request = {item["proposal_bound_grant_request"]["request_sha256"]: item
                  for item in entries}
    keys = [(row["primary_request_sha256"], row["request_role"], row["request_sha256"])
            for row in rows]
    if keys != sorted(keys) or len(keys) != len(set(keys)):
        raise ContractError("grant_relation_matrix must be strictly tuple-sorted and unique")
    request_ids = [row["request_sha256"] for row in rows]
    if set(request_ids) != set(by_request) or len(request_ids) != len(set(request_ids)):
        raise ContractError("each entry must have exactly one relation row")
    groups = _rows_by_primary(rows)
    if any(primary not in by_request for primary in groups):
        raise ContractError("relation matrix references an absent primary request")
    for primary, group in groups.items():
        _validate_group(primary, group, by_request)

