"""Deterministic aligned unsigned ATS projection golden fixture."""

from __future__ import annotations

import hashlib
from pathlib import Path

from approval_record_contract.constants import (
    APPROVAL_API, CANONICALIZATION as APPROVAL_CANONICALIZATION,
    EFFECT_VOCABULARY_SHA256 as APPROVAL_VOCABULARY_SHA256, KIND as APPROVAL_KIND,
)
from approval_record_contract.record import approval_ref, seal_record
from capability_grant_contract.canonical import digest as grant_digest
from capability_grant_contract.constants import (
    ACTION_DOMAIN, CANONICALIZATION as GRANT_CANONICALIZATION,
    GRANT_API, GRANT_KIND, VOCABULARY_SHA256,
)
from capability_grant_contract.grant import grant_sha256, validate_grant
from kernel_decision_contract.constants import (
    ATOM_PREFIX, CANONICALIZATION as TRANSACTION_CANONICALIZATION,
    TRANSACTION_API, TRANSACTION_KIND, TRANSACTION_MODE,
)
from kernel_decision_contract.transaction import seal_decision_transaction

from .closure import decode_projection_closure, derive_projection_closure
from .codec import ContractError, canonical_json, read_bounded_file
from .constants import FIXTURE_PATH, MAX_CLOSURE_BYTES
from .projection import false_attestations

GOLDEN_SHA256 = "c7bf09f50ba8ef07a55dc92d94f794e62ebcda29ca4391e0be81a52a82cfa4e2"


def _principal(identifier: str, principal_type: str,
               domain: str = "forgeos.fixture") -> dict[str, object]:
    return {"authority_domain": domain, "principal_id": identifier,
            "principal_type": principal_type}


def _task() -> dict[str, object]:
    return {
        "attempt_id": None, "change_id": "change-ats-projection-v1",
        "environment_class": "development", "environment_id": "fixture-development",
        "node_id": "node-ats-projection", "project_id": "forgeos",
        "role": "repository-reader", "run_id": "run-ats-projection-v1",
        "target_id": None, "task_id": "task-ats-projection-v1",
    }


def _transaction_bindings() -> dict[str, object]:
    return {
        "context_sha256": "1" * 64,
        "environment_profile_id": "fixture-environment-v1",
        "environment_sha256": "2" * 64,
        "policy_sha256": "3" * 64,
        "source_profile_id": "fixture-source-v1",
        "source_revision": "fixture-revision-0132",
        "source_tree_sha256": "4" * 64,
    }


def _capability() -> dict[str, object]:
    return {
        "capability_contract_sha256": "5" * 64,
        "capability_id": "repository-reader",
        "capability_version": "1",
    }


def fixture_requested_action() -> dict[str, object]:
    return {
        "effect_id": "repo.read",
        "resources": [{"match": "exact", "path": "docs/README.md",
                       "scope_kind": "repo_path"}],
        "usage": {
            "call_count": 1, "cost_usd_micros": 0, "input_tokens": 0,
            "network_bytes": 0, "output_bytes": 4_096, "output_tokens": 0,
            "timeout_ms": 2_000,
        },
    }


def _budget(calls: int, output_bytes: int, timeout_ms: int) -> dict[str, object]:
    return {
        "max_calls": calls, "max_cost_usd_micros": 0,
        "max_input_tokens": 0, "max_network_bytes": 0,
        "max_output_bytes": output_bytes, "max_output_tokens": 0,
        "timeout_ms": timeout_ms,
    }


def fixture_transaction(action: dict[str, object]) -> dict[str, object]:
    action_sha256 = grant_digest(ACTION_DOMAIN, action)
    goal_sha256 = "6" * 64
    input_sha256 = "7" * 64
    candidate = {
        "accountable_owner": _principal("fixture-accountable-owner", "human"),
        "actor": _principal("fixture-repository-reader", "agent"),
        "api_version": TRANSACTION_API, "attestations": false_attestations(),
        "bindings": _transaction_bindings(), "budget": _budget(2, 8_192, 4_000),
        "canonicalization": TRANSACTION_CANONICALIZATION,
        "completion_condition": {"condition_ref": "fixture/repository-read-complete",
                                 "condition_sha256": "8" * 64},
        "compensation": {"applicability": "not_applicable", "capability": None,
                         "requested_action_sha256": None},
        "created_at_unix_ms": 1_795_000_000_000,
        "decision_transaction_id": "", "decision_transaction_sha256": "",
        "goal_atom_ref": {"atom_id": f"{ATOM_PREFIX}{goal_sha256}",
                          "atom_sha256": goal_sha256},
        "guard_atom_refs": [], "idempotency_key": "ats-projection-fixture-read-v1",
        "kind": TRANSACTION_KIND,
        "options": [{"capability": _capability(), "option_id": "read-documentation",
                     "requested_action_sha256": action_sha256}],
        "proof_obligations": [{"obligation_id": "read-receipt",
                               "predicate_sha256": "9" * 64,
                               "required_evidence_kinds": ["artifact_receipt"]}],
        "read_artifact_receipt_refs": [{
            "artifact_receipt_id": f"artifact-receipt-{input_sha256}",
            "artifact_receipt_sha256": input_sha256,
        }],
        "selected_option_id": "read-documentation", "selection_basis_sha256": "a" * 64,
        "task_binding": _task(), "transaction_mode": TRANSACTION_MODE,
        "trigger_atom_refs": [],
        "verifier": {"capability": {"capability_contract_sha256": "b" * 64,
                                     "capability_id": "repository-read-verifier",
                                     "capability_version": "1"},
                     "independence_basis_sha256": "c" * 64,
                     "principal": _principal("fixture-read-verifier", "service"),
                     "timeout_ms": 2_000},
        "write_preconditions": [], "write_slots": [],
    }
    return seal_decision_transaction(candidate)


def _approval_bindings() -> dict[str, object]:
    return {
        "artifacts": [{"artifact_kind": "read-plan",
                       "artifact_ref": "fixture/read-plan-v1",
                       "artifact_sha256": "d" * 64}],
        "context_sha256": "1" * 64, "impact_sha256": "e" * 64,
        "plan_sha256": "f" * 64, "policy_sha256": "3" * 64,
        "risk_sha256": "0" * 64, "source_revision": "fixture-revision-0132",
        "source_tree_sha256": "4" * 64,
    }


def fixture_approval_record() -> dict[str, object]:
    candidate = {
        "api_version": APPROVAL_API, "approval_id": "", "approval_sha256": "",
        "approver": _principal("fixture-read-approver", "operator",
                               "forgeos.fixture.approval"),
        "authority_proof": {
            "authority_source": {"authority_class": "external_operator",
                                 "authority_domain": "forgeos.fixture.approval",
                                 "principal_id": "fixture-read-approver",
                                 "principal_type": "operator"},
            "key_id": "fixture-approval-key-0132",
            "proof_base64url": "YXBwcm92YWwtcHJvb2YtMDEzMg",
            "proof_kind": "attestation", "proof_profile_id": "fixture-proof/v1",
            "proof_profile_sha256": "1" * 64,
            "trust_domain": "forgeos.fixture.approval", "trust_epoch": 1,
        },
        "bindings": _approval_bindings(), "canonicalization": APPROVAL_CANONICALIZATION,
        "conditions": [], "decision": "approve",
        "decision_basis": {"rationale_ref": "fixture/read-rationale-v1",
                           "rationale_sha256": "2" * 64,
                           "reason_codes": ["declared_read_scope_reviewed"]},
        "effect_vocabulary_sha256": APPROVAL_VOCABULARY_SHA256,
        "kind": APPROVAL_KIND, "risk_acceptance_refs": [],
        "scope": {"change_id": "change-ats-projection-v1", "effect_id": "repo.read",
                  "environment_class": "development", "environment_id": "fixture-development",
                  "gate_id": None, "materiality_level": "L2", "project_id": "forgeos",
                  "scope_type": "effect"},
        "separation_of_duty": {
            "implementers": [_principal("fixture-read-implementer", "agent")],
            "proof_base64url": "c2VwYXJhdGlvbi1wcm9vZi0wMTMy",
            "proof_profile_id": "fixture-sod/v1", "proof_profile_sha256": "3" * 64,
            "requester": _principal("fixture-read-requester", "agent"),
            "required_distinctions": ["approver_not_implementer",
                                      "approver_not_requester", "approver_not_subject"],
        },
        "subject": _principal("fixture-repository-reader", "agent"),
        "validity": {"expires_at_unix_ms": 1_795_003_600_000,
                     "issued_at_unix_ms": 1_795_000_000_000,
                     "not_before_unix_ms": 1_795_000_000_000,
                     "revoked_at_unix_ms": None, "transferable": False},
    }
    return seal_record(candidate)


def _grant_bindings() -> dict[str, object]:
    return {
        "context_sha256": "1" * 64, "grant_request_sha256": "d" * 64,
        "impact_sha256": "e" * 64, "plan_sha256": "f" * 64,
        "policy_sha256": "3" * 64, "risk_sha256": "0" * 64,
        "source_revision": "fixture-revision-0132", "source_tree_sha256": "4" * 64,
    }


def fixture_grant(approval: dict[str, object]) -> dict[str, object]:
    candidate = {
        "api_version": GRANT_API, "approval_refs": [approval_ref(approval)],
        "authority_proof": {
            "issuer": {"authority_class": "external_operator",
                       "authority_domain": "forgeos.fixture.grant",
                       "principal_id": "fixture-grant-issuer", "principal_type": "operator"},
            "key_id": "fixture-grant-key-0132",
            "proof_base64url": "Z3JhbnQtcHJvb2YtMDEzMg",
            "proof_profile_id": "fixture-proof/v1", "proof_profile_sha256": "4" * 64,
            "trust_domain": "forgeos.fixture.grant", "trust_epoch": 1,
        },
        "bindings": _grant_bindings(), "budget": _budget(4, 16_384, 8_000),
        "canonicalization": GRANT_CANONICALIZATION, "capability": _capability(),
        "effect_vocabulary_sha256": VOCABULARY_SHA256,
        "grant_id": "", "grant_sha256": "", "issuance_phase": "plan_finalization",
        "kind": GRANT_KIND,
        "scope": {"allow": [{"resources": [{"match": "exact",
                                               "path": "docs/README.md",
                                               "scope_kind": "repo_path"}]}],
                  "deny": [], "effect_id": "repo.read"},
        "separation_of_duty": {
            "requester": _principal("fixture-read-requester", "agent"),
            "required_distinctions": ["issuer_not_requester", "issuer_not_subject"],
        },
        "subject": _principal("fixture-repository-reader", "agent"),
        "task_binding": _task(),
        "usage_policy": {"atomic_reservation_required": True,
                         "concurrent_use": "forbidden", "consumption_mode": "bounded_calls",
                         "replay": "receipt_only_no_reexecute", "uncertain_effect": "quarantine",
                         "usage_ledger_required": True},
        "validity": {"expires_at_unix_ms": 1_795_003_600_000,
                     "issued_at_unix_ms": 1_795_000_000_000,
                     "not_before_unix_ms": 1_795_000_000_000,
                     "transferable": False},
    }
    digest = grant_sha256(candidate)
    candidate["grant_id"] = f"capability-grant-{digest}"
    candidate["grant_sha256"] = digest
    return validate_grant(candidate)


def golden_projection_closure() -> dict[str, object]:
    action = fixture_requested_action()
    transaction = fixture_transaction(action)
    approval = fixture_approval_record()
    grant = fixture_grant(approval)
    return derive_projection_closure(transaction, grant, action, [approval])


def golden_bytes() -> bytes:
    return canonical_json(golden_projection_closure(), MAX_CLOSURE_BYTES) + b"\n"


def load_golden(repo_root: Path) -> dict[str, object]:
    raw = read_bounded_file(repo_root / FIXTURE_PATH, "ATS projection golden",
                            MAX_CLOSURE_BYTES)
    if hashlib.sha256(raw).hexdigest() != GOLDEN_SHA256:
        raise ContractError("ATS projection golden physical SHA-256 mismatch")
    if raw != golden_bytes():
        raise ContractError("ATS projection golden differs from deterministic reconstruction")
    return decode_projection_closure(raw[:-1])
