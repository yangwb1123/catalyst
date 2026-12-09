"""Pure two-input derivation of the authority-neutral graph envelope."""

from __future__ import annotations

from .codec import canonical_json, self_digest
from .constants import CANONICAL, DOMAINS, ENVELOPE_API, MAX_ENVELOPE_BYTES
from .edges import build_edges, enforce_locator_bound
from .nodes import build_nodes
from .provenance import build_extractor, build_sources
from .request import build_request
from .snapshot import build_snapshot


def derive_envelope(ownership_projection_json: bytes,
                    project_source_snapshot_json: bytes) -> dict[str, object]:
    request, inputs = build_request(
        ownership_projection_json, project_source_snapshot_json)
    sources, project_source = build_sources(inputs)
    extractor = build_extractor(sources)
    nodes, owner_nodes, capability_nodes, locators = build_nodes(
        inputs, sources, project_source, extractor)
    source_ids = sorted(item["source_id"] for item in sources)
    edges = build_edges(
        inputs, owner_nodes, capability_nodes, locators, source_ids,
        extractor["extractor_sha256"])
    enforce_locator_bound(nodes, edges)
    snapshot = build_snapshot(
        request["project_id"], request["request_sha256"], sources,
        [extractor], nodes, edges)
    value = {
        "api_version": ENVELOPE_API,
        "canonicalization": CANONICAL,
        "envelope_sha256": "",
        "request": request,
        "snapshot": snapshot,
    }
    value["envelope_sha256"] = self_digest(
        DOMAINS["envelope"], value, "envelope_sha256", MAX_ENVELOPE_BYTES)
    canonical_json(value, MAX_ENVELOPE_BYTES)
    return value
