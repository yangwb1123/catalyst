"""Strict upstream reconstruction and fixed-path content cross-binding."""

from __future__ import annotations

import base64
import binascii
from dataclasses import dataclass

from planning_capability_ownership_projection.projection import decode_projection
from project_source_snapshot_contract.validation import decode_production

from .codec import ContractError
from .constants import (
    CATALOG_PATH, MAPPING_PATH, MAX_OWNERSHIP_BYTES, MAX_PROJECT_SOURCE_BYTES,
)


@dataclass(frozen=True)
class Inputs:
    ownership: dict[str, object]
    project_source: dict[str, object]

    @property
    def project_id(self) -> str:
        return self.project_source["request"]["project_id"]

    @property
    def run_id(self) -> str:
        return self.project_source["request"]["run_id"]


def _upstream(callable_, raw: bytes, label: str) -> dict[str, object]:
    try:
        return callable_(raw)
    except (ValueError, KeyError, TypeError, IndexError, UnicodeError) as error:
        raise ContractError(f"{label}: {error}") from error


def _source_bytes(source: dict[str, object], label: str) -> bytes:
    encoded = source["content_base64"]
    try:
        raw = base64.b64decode(encoded, validate=True)
    except (binascii.Error, ValueError, TypeError) as error:
        raise ContractError(f"{label}: invalid embedded source") from error
    return raw


def _entry(manifest: dict[str, object], path: str) -> dict[str, object]:
    matches = [item for item in manifest["entries"] if item["path"] == path]
    if len(matches) != 1:
        raise ContractError(f"project source manifest must contain exactly one {path!r}")
    entry = matches[0]
    if entry["kind"] != "regular":
        raise ContractError(f"project source manifest {path!r} must be regular")
    return entry


def _cross_bind(ownership: dict[str, object], project: dict[str, object]) -> None:
    request = ownership["request"]
    manifest = project["snapshot"]["source_manifest"]
    for path, field in ((CATALOG_PATH, "catalog_source"),
                        (MAPPING_PATH, "mapping_source")):
        source = request[field]
        entry = _entry(manifest, path)
        if entry["bytes"] != source["content_bytes"]:
            raise ContractError(f"project source manifest {path!r} byte count mismatch")
        if entry["content_sha256"] != source["content_sha256"]:
            raise ContractError(f"project source manifest {path!r} digest mismatch")
        if len(_source_bytes(source, f"ownership.{field}")) != entry["bytes"]:
            raise ContractError(f"ownership {field} reconstructed bytes mismatch")


def parse_inputs(ownership_raw: bytes, project_source_raw: bytes) -> Inputs:
    if not isinstance(ownership_raw, bytes) or not 1 <= len(ownership_raw) <= MAX_OWNERSHIP_BYTES:
        raise ContractError("ownership projection bytes outside bound")
    if (not isinstance(project_source_raw, bytes) or
            not 1 <= len(project_source_raw) <= MAX_PROJECT_SOURCE_BYTES):
        raise ContractError("project source production bytes outside bound")
    ownership = _upstream(decode_projection, ownership_raw, "ownership projection")
    project = _upstream(decode_production, project_source_raw,
                        "project source snapshot production")
    _cross_bind(ownership, project)
    return Inputs(ownership, project)
