"""Declared primary owner-to-capability edges."""

from __future__ import annotations

from .codec import ContractError
from .constants import MAX_AGGREGATE_LOCATORS, MAX_EDGES
from .inputs import Inputs
from .records import EDGE_IDENTITY_FIELDS, ensure_unique, knowledge_defaults, seal_record


def _edge(from_id: str, to_id: str, locators: list[dict[str, object]],
          source_ids: list[str], extractor_sha256: str) -> dict[str, object]:
    body = {
        "category_axes": ["ownership"],
        "from_node_id": from_id,
        "identity_profile_id": "planning-declared-primary-ownership-v1",
        "import_discriminator": None,
        "parallel_discriminator": "declared_primary_owner",
        "relation": "owns",
        "source_role": None,
        "to_node_id": to_id,
    }
    body.update(knowledge_defaults())
    body.update({
        "extractor_sha256s": [extractor_sha256],
        "source_ids": list(source_ids),
        "source_locators": list(locators),
    })
    return seal_record("edge", body, EDGE_IDENTITY_FIELDS)


def build_edges(inputs: Inputs, owner_nodes: dict[str, dict[str, object]],
                capability_nodes: dict[str, dict[str, object]], locators,
                source_ids: list[str], extractor_sha256: str) -> list[dict[str, object]]:
    edges = []
    for binding in inputs.ownership["bindings"]:
        owner = owner_nodes.get(binding["owner_skill"])
        capability = capability_nodes.get(binding["capability_id"])
        if owner is None or capability is None:
            raise ContractError("declared ownership edge has dangling endpoint")
        edges.append(_edge(owner["node_id"], capability["node_id"], locators,
                           source_ids, extractor_sha256))
    edges.sort(key=lambda item: item["edge_id"])
    if not 1 <= len(edges) <= MAX_EDGES:
        raise ContractError("edge count outside bound")
    ensure_unique(edges, "edge_id", "edges")
    endpoint_ids = {item["node_id"] for item in [*owner_nodes.values(),
                                                  *capability_nodes.values()]}
    if any(item["from_node_id"] not in endpoint_ids or
           item["to_node_id"] not in endpoint_ids for item in edges):
        raise ContractError("edge endpoint is dangling")
    return edges


def enforce_locator_bound(nodes: list[dict[str, object]],
                          edges: list[dict[str, object]]) -> None:
    total = sum(len(item["source_locators"]) for item in [*nodes, *edges])
    if total > MAX_AGGREGATE_LOCATORS:
        raise ContractError("aggregate source locator count outside bound")
