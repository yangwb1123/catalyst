"""Deterministic compact golden wrapper for the ADR-0138 envelope."""

from __future__ import annotations

import hashlib
import os
import stat
from pathlib import Path

from planning_capability_ownership_projection.codec import (
    ContractError as OwnershipError, canonical_json as upstream_json,
)
from planning_capability_ownership_projection.constants import FIXTURE_SHA256 as OWNERSHIP_SHA
from planning_capability_ownership_projection.fixture import load_golden as load_ownership
from project_source_snapshot_contract import build_production
from project_source_snapshot_contract.codec import canonical_json as project_json

from .codec import ContractError, canonical_json, decode_canonical
from .constants import (
    CANONICAL, CATALOG_PATH, FIXTURE_API, FIXTURE_FIELDS, FIXTURE_INPUT_FIELDS,
    FIXTURE_PATH, FIXTURE_SEMANTICS, FIXTURE_SHA256, FIXTURE_EXPECTED_FIELDS,
    MAPPING_PATH, MAX_FIXTURE_BYTES,
)
from .derive import derive_envelope
from .shapes import exact_object, fixed, hash_value, identifier, integer
from .validation import decode_envelope

PROJECT_ID = "fixture-planning-owner-graph"
RUN_ID = "fixture-owner-graph-001"
SOURCE_REVISION = "git-sha1:" + "3" * 40


def _project_source(projection: dict[str, object], project_id: str,
                    run_id: str, revision: str) -> bytes:
    request = projection["request"]
    entries = []
    for path, field in ((CATALOG_PATH, "catalog_source"),
                        (MAPPING_PATH, "mapping_source")):
        source = request[field]
        entries.append({
            "bytes": source["content_bytes"],
            "content_sha256": source["content_sha256"],
            "executable": False,
            "index_mode": "100644",
            "kind": "regular",
            "path": path,
            "tracking": "tracked",
        })
    git_raw = b"adr-0138-contract-fixture-git"
    git = {
        "executable_bytes": len(git_raw),
        "executable_sha256": hashlib.sha256(git_raw).hexdigest(),
        "version": "git version 2.50.1",
    }
    value = build_production(project_id, run_id, entries, [], git, 0, revision)
    return project_json(value)


def fixture_envelope(repo_root: Path, project_id: str = PROJECT_ID,
                     run_id: str = RUN_ID,
                     revision: str = SOURCE_REVISION) -> dict[str, object]:
    try:
        projection = load_ownership(repo_root)["projection"]
    except OwnershipError as error:
        raise ContractError(f"ownership fixture: {error}") from error
    ownership_raw = upstream_json(projection)
    return derive_envelope(
        ownership_raw, _project_source(projection, project_id, run_id, revision))


def _expected(envelope: dict[str, object]) -> dict[str, object]:
    snapshot = envelope["snapshot"]
    fields = FIXTURE_EXPECTED_FIELDS - {
        "canonical_envelope_json", "edge_count", "node_count", "envelope_sha256",
        "request_sha256",
    }
    value = {field: snapshot[field] for field in fields}
    value.update({
        "canonical_envelope_json": canonical_json(envelope).decode("utf-8"),
        "edge_count": len(snapshot["edges"]),
        "envelope_sha256": envelope["envelope_sha256"],
        "node_count": len(snapshot["nodes"]),
        "request_sha256": envelope["request"]["request_sha256"],
    })
    return value


def golden_value(repo_root: Path) -> dict[str, object]:
    envelope = fixture_envelope(repo_root)
    return {
        "api_version": FIXTURE_API,
        "canonicalization": CANONICAL,
        "expected": _expected(envelope),
        "fixture_semantics": FIXTURE_SEMANTICS,
        "input": {
            "ownership_fixture_sha256": OWNERSHIP_SHA,
            "project_id": PROJECT_ID,
            "run_id": RUN_ID,
            "source_revision": SOURCE_REVISION,
        },
    }


def _validate_input(value: object) -> dict[str, object]:
    item = exact_object(value, FIXTURE_INPUT_FIELDS, "golden.input")
    hash_value(item["ownership_fixture_sha256"],
               "golden.input.ownership_fixture_sha256")
    fixed(item["ownership_fixture_sha256"], OWNERSHIP_SHA,
          "golden.input.ownership_fixture_sha256")
    identifier(item["project_id"], "golden.input.project_id")
    identifier(item["run_id"], "golden.input.run_id")
    fixed(item["source_revision"], SOURCE_REVISION, "golden.input.source_revision")
    return item


def validate_golden(value: object, repo_root: Path) -> dict[str, object]:
    golden = exact_object(value, FIXTURE_FIELDS, "golden")
    fixed(golden["api_version"], FIXTURE_API, "golden.api_version")
    fixed(golden["canonicalization"], CANONICAL, "golden.canonicalization")
    fixed(golden["fixture_semantics"], FIXTURE_SEMANTICS, "golden.fixture_semantics")
    inputs = _validate_input(golden["input"])
    expected = exact_object(golden["expected"], FIXTURE_EXPECTED_FIELDS,
                            "golden.expected")
    for field, value in expected.items():
        if field in {"edge_count", "node_count"}:
            integer(value, 1, 576, f"golden.expected.{field}")
        elif field == "canonical_envelope_json":
            if not isinstance(value, str):
                raise ContractError("golden.expected.canonical_envelope_json: expected string")
            decode_envelope(value.encode("utf-8"))
        elif field == "snapshot_id":
            fixed(isinstance(value, str) and value.startswith("graph-snapshot-"), True,
                  "golden.expected.snapshot_id prefix")
        else:
            hash_value(value, f"golden.expected.{field}")
    envelope = fixture_envelope(repo_root, inputs["project_id"], inputs["run_id"],
                                inputs["source_revision"])
    if canonical_json(expected) != canonical_json(_expected(envelope)):
        raise ContractError("golden expected values differ from exact reconstruction")
    return golden


def _identity(info: os.stat_result) -> tuple[int, ...]:
    return (info.st_dev, info.st_ino, info.st_mode, info.st_size,
            info.st_mtime_ns, info.st_ctime_ns)


def read_regular_bytes(path: Path, maximum: int, label: str) -> bytes:
    """Bound a checker read and reject nonregular leaves before reading."""
    listed = path.lstat()
    if not stat.S_ISREG(listed.st_mode):
        raise ContractError(f"{label}: expected a regular non-symlink file")
    flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_NONBLOCK", 0)
    descriptor = os.open(path, flags)
    try:
        before = os.fstat(descriptor)
        if not stat.S_ISREG(before.st_mode) or _identity(before) != _identity(listed):
            raise ContractError(f"{label}: file changed before read")
        if not 1 <= before.st_size <= maximum:
            raise ContractError(f"{label}: byte length must be 1..{maximum}")
        with os.fdopen(descriptor, "rb", closefd=False) as stream:
            raw = stream.read(maximum + 1)
        if (len(raw) != before.st_size
                or _identity(os.fstat(descriptor)) != _identity(before)
                or _identity(path.lstat()) != _identity(before)):
            raise ContractError(f"{label}: file changed during read")
    except MemoryError as error:
        raise ContractError(f"{label}: bounded read exhausted memory") from error
    finally:
        os.close(descriptor)
    return raw


def load_golden(repo_root: Path) -> dict[str, object]:
    raw = read_regular_bytes(repo_root / FIXTURE_PATH, MAX_FIXTURE_BYTES, "golden fixture")
    if raw.endswith(b"\n"):
        raise ContractError("golden fixture must not have a terminal LF")
    if hashlib.sha256(raw).hexdigest() != FIXTURE_SHA256:
        raise ContractError("golden fixture physical SHA-256 drifted")
    value = decode_canonical(raw, MAX_FIXTURE_BYTES, "golden fixture")
    return validate_golden(value, repo_root)
