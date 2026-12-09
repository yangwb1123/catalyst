"""GrantRequestSet v1 identity, sealing, validation, and decoding."""

from __future__ import annotations

import hashlib

from .codec import ContractError, bounded_deepcopy, canonical_json, decode_canonical_json
from .constants import MAX_SET_BYTES, SET_DOMAIN, SET_FIELDS, SET_PREFIX
from .relations import validate_relations
from .shape import validate_set_shape


def _blanked(value: object) -> dict[str, object]:
    if type(value) is not dict or set(value) != SET_FIELDS:
        raise ContractError("GrantRequestSet digest input must have exact fields")
    result = bounded_deepcopy(value, MAX_SET_BYTES)
    result["request_set_id"], result["request_set_sha256"] = "", ""
    return result


def request_set_digest(value: object) -> str:
    candidate = validate_set_shape(_blanked(value), allow_blank=True)
    validate_relations(candidate)
    return hashlib.sha256(SET_DOMAIN + canonical_json(candidate, MAX_SET_BYTES)).hexdigest()


def validate_request_set(value: object) -> dict[str, object]:
    request_set = validate_set_shape(value)
    validate_relations(request_set)
    canonical_json(request_set, MAX_SET_BYTES)
    if request_set["request_set_sha256"] != request_set_digest(request_set):
        raise ContractError("request_set_sha256 does not match the canonical preimage")
    return request_set


def seal_request_set(value: object) -> dict[str, object]:
    request_set = bounded_deepcopy(value, MAX_SET_BYTES)
    if (type(request_set) is not dict or request_set.get("request_set_id") != "" or
            request_set.get("request_set_sha256") != ""):
        raise ContractError("sealing a request set requires blank identity fields")
    validate_set_shape(request_set, allow_blank=True)
    validate_relations(request_set)
    digest = request_set_digest(request_set)
    request_set["request_set_id"] = f"{SET_PREFIX}{digest}"
    request_set["request_set_sha256"] = digest
    return validate_request_set(request_set)


def decode_request_set(raw: bytes) -> dict[str, object]:
    return validate_request_set(decode_canonical_json(raw, MAX_SET_BYTES))

