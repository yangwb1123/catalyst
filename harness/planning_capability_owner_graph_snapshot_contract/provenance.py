"""Two typed source records and one deterministic projector record."""

from __future__ import annotations

from .constants import PROFILE_ID
from .inputs import Inputs
from .records import seal_record


def _source(body: dict[str, object]) -> dict[str, object]:
    return seal_record("source", body, tuple(sorted(body)))


def ownership_source(inputs: Inputs) -> dict[str, object]:
    projection = inputs.ownership
    return _source({
        "ownership_projection_api_version": projection["api_version"],
        "ownership_projection_mode": projection["projection_mode"],
        "ownership_projection_request_sha256": projection["request_sha256"],
        "ownership_projection_sha256": projection["projection_sha256"],
        "ownership_projection_status": projection["status"],
        "source_type": "planning_capability_ownership_projection",
    })


def project_source(inputs: Inputs) -> dict[str, object]:
    production = inputs.project_source
    snapshot = production["snapshot"]
    manifest = snapshot["source_manifest"]
    return _source({
        "atomic": snapshot["atomic"],
        "currentness": snapshot["currentness"],
        "freshness": snapshot["freshness"],
        "production_api_version": production["api_version"],
        "production_envelope_sha256": production["envelope_sha256"],
        "profile_id": snapshot["profile_id"],
        "project_id": snapshot["project_id"],
        "project_snapshot_api_version": snapshot["api_version"],
        "project_snapshot_id": snapshot["snapshot_id"],
        "project_snapshot_sha256": snapshot["snapshot_sha256"],
        "run_id": snapshot["run_id"],
        "source_manifest_sha256": snapshot["source_manifest_sha256"],
        "source_revision": manifest["source_revision"],
        "source_type": "project_source_snapshot",
        "system_completeness": snapshot["system_completeness"],
    })


def build_sources(inputs: Inputs) -> tuple[list[dict[str, object]], dict[str, object]]:
    ownership = ownership_source(inputs)
    project = project_source(inputs)
    return sorted([ownership, project], key=lambda item: item["source_id"]), project


def build_extractor(sources: list[dict[str, object]]) -> dict[str, object]:
    body = {
        "extractor_type": "planning_capability_owner_graph_snapshot_projector",
        "extractor_version": "v1",
        "input_source_ids": sorted(item["source_id"] for item in sources),
        "producer_id": "forgeos.planning-capability-owner-graph-snapshot-projector",
        "producer_type": "tool",
        "producer_version": "v1",
        "projector_profile_id": PROFILE_ID,
    }
    return seal_record("extractor", body, tuple(sorted(body)))
