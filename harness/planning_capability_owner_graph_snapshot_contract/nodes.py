"""Declared Skill-package owner and planning capability graph nodes."""

from __future__ import annotations

from .codec import ContractError
from .constants import (
    CATALOG_PATH, MAPPING_PATH, MAX_CAPABILITIES, MAX_NODES, MAX_OWNERS,
)
from .inputs import Inputs
from .records import NODE_IDENTITY_FIELDS, ensure_unique, knowledge_defaults, seal_record


def _locator(path: str, role: str, content_sha256: str,
             project_source_id: str) -> dict[str, object]:
    return {
        "content_sha256": content_sha256,
        "path": path,
        "role": role,
        "source_id": project_source_id,
    }


def _node(body: dict[str, object], locators: list[dict[str, object]],
          source_ids: list[str], extractor_sha256: str) -> dict[str, object]:
    body.update(knowledge_defaults())
    body.update({
        "extractor_sha256s": [extractor_sha256],
        "source_ids": list(source_ids),
        "source_locators": locators,
    })
    return seal_record("node", body, NODE_IDENTITY_FIELDS)


def _owner_node(owner: str, project_id: str, mapping_locator,
                source_ids: list[str], extractor_sha256: str) -> dict[str, object]:
    return _node({
        "identity_namespace": "planning",
        "identity_profile_id": "declared-planning-skill-package-owner-v1",
        "node_type": "owner",
        "project_id": project_id,
        "qualified_name_components": [owner],
    }, [mapping_locator], source_ids, extractor_sha256)


def _capability_node(capability: str, project_id: str, locators,
                     source_ids: list[str], extractor_sha256: str) -> dict[str, object]:
    return _node({
        "identity_namespace": "planning",
        "identity_profile_id": "planning-fine-capability-id-v1",
        "node_type": "business_capability",
        "project_id": project_id,
        "qualified_name_components": [capability],
    }, locators, source_ids, extractor_sha256)


def build_nodes(inputs: Inputs, sources: list[dict[str, object]],
                project_source: dict[str, object], extractor: dict[str, object]):
    projection = inputs.ownership
    request = projection["request"]
    catalog = _locator(CATALOG_PATH, "capability_catalog",
                       request["catalog_source"]["content_sha256"],
                       project_source["source_id"])
    mapping = _locator(MAPPING_PATH, "capability_skill_map",
                       request["mapping_source"]["content_sha256"],
                       project_source["source_id"])
    bindings = projection["bindings"]
    owners = sorted({item["owner_skill"] for item in bindings}, key=lambda item: item.encode())
    if not 1 <= len(owners) <= MAX_OWNERS:
        raise ContractError("declared owner count outside bound")
    if len(owners) != projection["coverage"]["mapping_package_count"]:
        raise ContractError("declared owner count does not conserve mapping packages")
    if not 1 <= len(bindings) <= MAX_CAPABILITIES:
        raise ContractError("capability count outside bound")
    source_ids = sorted(item["source_id"] for item in sources)
    owner_nodes = {
        owner: _owner_node(owner, inputs.project_id, mapping, source_ids,
                           extractor["extractor_sha256"])
        for owner in owners
    }
    capability_nodes = {
        item["capability_id"]: _capability_node(
            item["capability_id"], inputs.project_id, [catalog, mapping], source_ids,
            extractor["extractor_sha256"])
        for item in bindings
    }
    if len(capability_nodes) != len(bindings):
        raise ContractError("capability identity duplicate")
    nodes = sorted([*owner_nodes.values(), *capability_nodes.values()],
                   key=lambda item: item["node_id"])
    if len(nodes) > MAX_NODES:
        raise ContractError("node count outside bound")
    ensure_unique(nodes, "node_id", "nodes")
    return nodes, owner_nodes, capability_nodes, [catalog, mapping]
