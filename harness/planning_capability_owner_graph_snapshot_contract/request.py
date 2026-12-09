"""Exact two-input request construction and validation."""

from __future__ import annotations

from .codec import (
    ContractError, canonical_json, decode_base64url, decode_canonical,
    encode_base64url, self_digest,
)
from .constants import (
    CANONICAL, DOMAINS, MAX_OWNERSHIP_BYTES, MAX_PROJECT_SOURCE_BYTES,
    MAX_REQUEST_BYTES, PROFILE_ID, REQUEST_API, REQUEST_FIELDS,
)
from .inputs import Inputs, parse_inputs
from .shapes import exact_object, fixed, hash_value, identifier


def build_request(ownership_raw: bytes,
                  project_source_raw: bytes) -> tuple[dict[str, object], Inputs]:
    inputs = parse_inputs(ownership_raw, project_source_raw)
    value = {
        "api_version": REQUEST_API,
        "canonicalization": CANONICAL,
        "ownership_projection_base64url": encode_base64url(ownership_raw),
        "ownership_projection_sha256": inputs.ownership["projection_sha256"],
        "project_id": inputs.project_id,
        "project_source_snapshot_envelope_sha256":
            inputs.project_source["envelope_sha256"],
        "project_source_snapshot_production_base64url":
            encode_base64url(project_source_raw),
        "projector_profile_id": PROFILE_ID,
        "request_sha256": "",
        "run_id": inputs.run_id,
    }
    value["request_sha256"] = self_digest(
        DOMAINS["request"], value, "request_sha256", MAX_REQUEST_BYTES)
    canonical_json(value, MAX_REQUEST_BYTES)
    return value, inputs


def validate_request(value: object) -> tuple[dict[str, object], Inputs]:
    request = exact_object(value, REQUEST_FIELDS, "request")
    fixed(request["api_version"], REQUEST_API, "request.api_version")
    fixed(request["canonicalization"], CANONICAL, "request.canonicalization")
    fixed(request["projector_profile_id"], PROFILE_ID,
          "request.projector_profile_id")
    identifier(request["project_id"], "request.project_id")
    identifier(request["run_id"], "request.run_id")
    ownership_raw = decode_base64url(
        request["ownership_projection_base64url"], MAX_OWNERSHIP_BYTES,
        "request.ownership_projection_base64url")
    project_raw = decode_base64url(
        request["project_source_snapshot_production_base64url"],
        MAX_PROJECT_SOURCE_BYTES,
        "request.project_source_snapshot_production_base64url")
    expected, inputs = build_request(ownership_raw, project_raw)
    for field in ("ownership_projection_sha256",
                  "project_source_snapshot_envelope_sha256", "request_sha256"):
        hash_value(request[field], f"request.{field}")
    if canonical_json(request, MAX_REQUEST_BYTES) != canonical_json(
            expected, MAX_REQUEST_BYTES):
        raise ContractError("request differs from exact two-input reconstruction")
    return request, inputs


def decode_request(raw: bytes) -> tuple[dict[str, object], Inputs]:
    return validate_request(decode_canonical(raw, MAX_REQUEST_BYTES, "request"))
