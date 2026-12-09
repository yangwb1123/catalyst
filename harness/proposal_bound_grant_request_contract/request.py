"""Proposal-bound GrantRequest identity, sealing, and strict decoding."""

from __future__ import annotations

import hashlib

from .codec import (
    ContractError, bounded_deepcopy, canonical_json, decode_canonical_json, exact_object,
)
from .constants import MAX_REQUEST_BYTES, REQUEST_DOMAIN, REQUEST_FIELDS, REQUEST_PREFIX
from .shape import validate_request_shape


def _blanked(value: object) -> dict[str, object]:
    exact_object(value, REQUEST_FIELDS, "request digest input")
    request = bounded_deepcopy(value, MAX_REQUEST_BYTES)
    request["request_id"], request["request_sha256"] = "", ""
    return request


def request_digest(value: object) -> str:
    request = validate_request_shape(_blanked(value), allow_blank=True)
    raw = canonical_json(request, MAX_REQUEST_BYTES)
    return hashlib.sha256(REQUEST_DOMAIN + raw).hexdigest()


def validate_request(value: object) -> dict[str, object]:
    request = validate_request_shape(value)
    canonical_json(request, MAX_REQUEST_BYTES)
    if request["request_sha256"] != request_digest(request):
        raise ContractError("request_sha256 does not match the canonical preimage")
    return request


def seal_request(value: object) -> dict[str, object]:
    request = bounded_deepcopy(value, MAX_REQUEST_BYTES)
    if (type(request) is not dict or request.get("request_id") != "" or
            request.get("request_sha256") != ""):
        raise ContractError("sealing a request requires blank identity fields")
    validate_request_shape(request, allow_blank=True)
    digest = request_digest(request)
    request["request_id"] = f"{REQUEST_PREFIX}{digest}"
    request["request_sha256"] = digest
    return validate_request(request)


def decode_request(raw: bytes) -> dict[str, object]:
    return validate_request(decode_canonical_json(raw, MAX_REQUEST_BYTES))
