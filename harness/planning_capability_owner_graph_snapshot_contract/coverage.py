"""Eleven-surface partial coverage and timeless UNKNOWN freshness."""

from __future__ import annotations

from .constants import FRESHNESS_REASONS, OWNER_POLICY_REASONS, SURFACES


def build_coverage(node_count: int, edge_count: int) -> dict[str, object]:
    surfaces = []
    for surface in SURFACES:
        if surface == "owner_policy":
            surfaces.append({
                "edge_count": edge_count,
                "node_count": node_count,
                "reason_codes": list(OWNER_POLICY_REASONS),
                "status": "partial",
                "surface": surface,
            })
        else:
            surfaces.append({
                "edge_count": 0,
                "node_count": 0,
                "reason_codes": [surface + "_surface_not_observed"],
                "status": "not_observed",
                "surface": surface,
            })
    return {"status": "partial", "surface_count": 11, "surfaces": surfaces}


def build_freshness() -> dict[str, object]:
    return {
        "expires_at_unix_ms": None,
        "observed_at_unix_ms": None,
        "reason_codes": list(FRESHNESS_REASONS),
        "status": "unknown",
    }
