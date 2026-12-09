"""Fail-closed exact reconstruction for complete ADR-0138 envelopes."""

from __future__ import annotations

from .codec import ContractError, canonical_json, decode_base64url, decode_canonical
from .constants import (
    CANONICAL, ENVELOPE_API, ENVELOPE_FIELDS, MAX_EDGES, MAX_ENVELOPE_BYTES,
    MAX_LOCATORS_PER_RECORD, MAX_NODES, MAX_OWNERSHIP_BYTES,
    MAX_PROJECT_SOURCE_BYTES, MAX_SNAPSHOT_BYTES, REQUEST_FIELDS, SNAPSHOT_FIELDS,
)
from .derive import derive_envelope
from .edges import enforce_locator_bound
from .shapes import bounded_list, exact_list, exact_object, fixed


def _limits(snapshot_value: object) -> dict[str, object]:
    snapshot = exact_object(snapshot_value, SNAPSHOT_FIELDS, "snapshot")
    exact_list(snapshot["sources"], 2, "snapshot.sources")
    exact_list(snapshot["extractors"], 1, "snapshot.extractors")
    bounded_list(snapshot["nodes"], MAX_NODES, "snapshot.nodes", 1)
    bounded_list(snapshot["edges"], MAX_EDGES, "snapshot.edges", 1)
    exact_list(snapshot["unresolved_nodes"], 0, "snapshot.unresolved_nodes")
    exact_list(snapshot["unresolved_edges"], 0, "snapshot.unresolved_edges")
    exact_list(snapshot["adr_0062_node_crosswalk"], 0,
               "snapshot.adr_0062_node_crosswalk")
    coverage = snapshot.get("coverage")
    if not isinstance(coverage, dict):
        raise ContractError("snapshot.coverage: expected object")
    exact_list(coverage.get("surfaces"), 11, "snapshot.coverage.surfaces")
    for collection in ("nodes", "edges"):
        for index, item in enumerate(snapshot[collection]):
            if not isinstance(item, dict):
                raise ContractError(f"snapshot.{collection}[{index}]: expected object")
            bounded_list(item.get("source_locators"), MAX_LOCATORS_PER_RECORD,
                         f"snapshot.{collection}[{index}].source_locators", 1)
    enforce_locator_bound(snapshot["nodes"], snapshot["edges"])
    canonical_json(snapshot, MAX_SNAPSHOT_BYTES)
    return snapshot


def validate_envelope(value: object) -> dict[str, object]:
    envelope = exact_object(value, ENVELOPE_FIELDS, "envelope")
    fixed(envelope["api_version"], ENVELOPE_API, "envelope.api_version")
    fixed(envelope["canonicalization"], CANONICAL, "envelope.canonicalization")
    request = exact_object(envelope["request"], REQUEST_FIELDS, "request")
    _limits(envelope["snapshot"])
    ownership = decode_base64url(
        request["ownership_projection_base64url"], MAX_OWNERSHIP_BYTES,
        "request.ownership_projection_base64url")
    project = decode_base64url(
        request["project_source_snapshot_production_base64url"],
        MAX_PROJECT_SOURCE_BYTES,
        "request.project_source_snapshot_production_base64url")
    expected = derive_envelope(ownership, project)
    if canonical_json(envelope, MAX_ENVELOPE_BYTES) != canonical_json(
            expected, MAX_ENVELOPE_BYTES):
        raise ContractError("envelope differs from exact two-input reconstruction")
    return envelope


def decode_envelope(raw: bytes) -> dict[str, object]:
    return validate_envelope(decode_canonical(raw, MAX_ENVELOPE_BYTES, "envelope"))


def validate_envelope_bytes(raw: bytes) -> list[str]:
    try:
        decode_envelope(raw)
        return []
    except ContractError as error:
        return [str(error)]
    except (KeyError, TypeError, ValueError, IndexError, UnicodeError,
            RecursionError, MemoryError) as error:
        return [f"ADR-0138 fail-closed nested value: {error}"]
