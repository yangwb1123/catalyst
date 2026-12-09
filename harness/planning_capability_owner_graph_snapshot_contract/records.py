"""Profile-specific identity-first records and structured set seals."""

from __future__ import annotations

from .codec import ContractError, digest, self_digest
from .constants import DOMAINS, MAX_SNAPSHOT_BYTES

NODE_IDENTITY_FIELDS = (
    "identity_namespace", "identity_profile_id", "node_type", "project_id",
    "qualified_name_components",
)
EDGE_IDENTITY_FIELDS = (
    "category_axes", "from_node_id", "identity_profile_id",
    "import_discriminator", "parallel_discriminator", "relation", "source_role",
    "to_node_id",
)

_KINDS = {
    "source": ("source_identity", "source", "graph-source-", "source_id",
               "source_identity_sha256", "source_sha256"),
    "extractor": ("extractor_identity", "extractor", "graph-extractor-",
                  "extractor_id", "extractor_identity_sha256", "extractor_sha256"),
    "node": ("node_identity", "node", "graph-node-", "node_id",
             "node_identity_sha256", "node_sha256"),
    "edge": ("edge_identity", "edge", "graph-edge-", "edge_id",
             "edge_identity_sha256", "edge_sha256"),
}


def seal_record(kind: str, body: dict[str, object],
                identity_fields: tuple[str, ...]) -> dict[str, object]:
    identity_domain, record_domain, prefix, id_field, identity_field, seal_field = (
        _KINDS[kind]
    )
    try:
        identity = {field: body[field] for field in identity_fields}
    except KeyError as error:
        raise ContractError(f"{kind} identity field missing: {error}") from error
    identity_sha = digest(DOMAINS[identity_domain], identity, MAX_SNAPSHOT_BYTES)
    value = dict(body)
    value[id_field] = prefix + identity_sha
    value[identity_field] = identity_sha
    value[seal_field] = ""
    value[seal_field] = self_digest(
        DOMAINS[record_domain], value, seal_field, MAX_SNAPSHOT_BYTES)
    return value


def structured_set_digest(domain: str,
                          items: list[dict[str, object]]) -> str:
    preimage = {"item_count": len(items), "items": items}
    return digest(DOMAINS[domain], preimage, MAX_SNAPSHOT_BYTES)


def ensure_unique(items: list[dict[str, object]], field: str, label: str) -> None:
    values = [item[field] for item in items]
    if len(values) != len(set(values)):
        raise ContractError(f"{label}: identity collision")


def ensure_global_unique(groups: list[tuple[list[dict[str, object]], str]],
                         snapshot_identity: str) -> None:
    seen: set[str] = set()
    for records, field in groups:
        for record in records:
            value = record[field]
            if value in seen:
                raise ContractError("global identity digest collision")
            seen.add(value)
    if snapshot_identity in seen:
        raise ContractError("snapshot identity digest collides with record identity")


def knowledge_defaults() -> dict[str, object]:
    return {
        "claim_record_ids": [],
        "data_classification": "unknown",
        "epistemic_status": "derived",
        "evidence_record_ids": [],
        "freshness_status": "unknown",
        "lifecycle_status": "unknown",
        "owner_node_ids": [],
        "owner_status": "unknown",
        "provenance_status": "unknown",
        "validity_status": "unknown",
    }
