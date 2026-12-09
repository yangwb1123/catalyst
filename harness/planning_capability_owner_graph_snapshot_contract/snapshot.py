"""Set seals and final ADR-0138 snapshot construction."""

from __future__ import annotations

from .codec import digest, self_digest
from .constants import (
    CANONICAL, DOMAINS, MAX_SNAPSHOT_BYTES, PROFILE_ID, RESULT, SNAPSHOT_API,
    SYSTEM_UNKNOWN_REASONS,
)
from .coverage import build_coverage, build_freshness
from .records import ensure_global_unique, structured_set_digest


def _set_digests(sources, extractors, nodes, edges):
    return {
        "source_set_sha256": structured_set_digest("source_set", sources),
        "extractor_set_sha256": structured_set_digest("extractor_set", extractors),
        "node_set_sha256": structured_set_digest("node_set", nodes),
        "edge_set_sha256": structured_set_digest("edge_set", edges),
        "unresolved_node_set_sha256": structured_set_digest(
            "unresolved_node_set", []),
        "unresolved_edge_set_sha256": structured_set_digest(
            "unresolved_edge_set", []),
        "crosswalk_set_sha256": structured_set_digest("crosswalk_set", []),
    }


def _identity(snapshot: dict[str, object]) -> dict[str, object]:
    fields = (
        "coverage_sha256", "crosswalk_set_sha256", "edge_set_sha256",
        "extractor_set_sha256", "node_set_sha256", "profile_id", "project_id",
        "request_sha256", "source_set_sha256", "unresolved_edge_set_sha256",
        "unresolved_node_set_sha256",
    )
    return {field: snapshot[field] for field in fields}


def build_snapshot(project_id: str, request_sha256: str, sources, extractors,
                   nodes, edges) -> dict[str, object]:
    coverage = build_coverage(len(nodes), len(edges))
    coverage_sha = digest(DOMAINS["coverage"], coverage, MAX_SNAPSHOT_BYTES)
    value = {
        "adr_0062_node_crosswalk": [],
        "api_version": SNAPSHOT_API,
        "canonicalization": CANONICAL,
        "coverage": coverage,
        "coverage_sha256": coverage_sha,
        "edges": edges,
        "extractors": extractors,
        "freshness": build_freshness(),
        "nodes": nodes,
        "profile_id": PROFILE_ID,
        "project_id": project_id,
        "request_sha256": request_sha256,
        "result": RESULT,
        "snapshot_id": "",
        "snapshot_identity_sha256": "",
        "snapshot_sha256": "",
        "sources": sources,
        "system_knowledge_status": "unknown",
        "system_unknown_reason_codes": list(SYSTEM_UNKNOWN_REASONS),
        "unresolved_edges": [],
        "unresolved_nodes": [],
        **_set_digests(sources, extractors, nodes, edges),
    }
    identity_sha = digest(
        DOMAINS["snapshot_identity"], _identity(value), MAX_SNAPSHOT_BYTES)
    value["snapshot_identity_sha256"] = identity_sha
    value["snapshot_id"] = "graph-snapshot-" + identity_sha
    ensure_global_unique([
        (sources, "source_identity_sha256"),
        (extractors, "extractor_identity_sha256"),
        (nodes, "node_identity_sha256"),
        (edges, "edge_identity_sha256"),
    ], identity_sha)
    value["snapshot_sha256"] = self_digest(
        DOMAINS["snapshot"], value, "snapshot_sha256", MAX_SNAPSHOT_BYTES)
    return value
