"""Bounded canonical JSON, Base64URL, and domain digest primitives."""

from __future__ import annotations

import base64
import binascii
import hashlib
import json
import re
import unicodedata

from .constants import (
    MAX_ARRAY_ITEMS, MAX_DEPTH, MAX_FIELDS, MAX_I64, MAX_STRING_BYTES, MIN_I64,
)


class ContractError(ValueError):
    """Input bytes or values violate ADR-0138."""


_STRUCTURAL = re.compile(rb'["{}\[\],]')
_STRING_BOUNDARY = re.compile(rb'["\\]')


def _skip_string(raw: bytes, start: int) -> int:
    while match := _STRING_BOUNDARY.search(raw, start):
        if match[0] == b'"':
            return match.end()
        start = match.end() + 1
    raise ContractError("unterminated JSON string")


def _preflight(raw: bytes) -> None:
    """Reject shallow-wide or deep containers before allocating a tree."""
    levels: list[tuple[bytes, int]] = []
    offset = 0
    while match := _STRUCTURAL.search(raw, offset):
        token, offset = match[0], match.end()
        if token == b'"':
            offset = _skip_string(raw, offset)
        elif token in (b"{", b"["):
            if len(levels) >= MAX_DEPTH:
                raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
            levels.append((token, 0))
        elif token in (b"}", b"]"):
            if not levels or (levels.pop()[0], token) not in ((b"{", b"}"), (b"[", b"]")):
                raise ContractError("mismatched JSON container")
        elif levels:
            opening, separators = levels[-1]
            maximum = MAX_FIELDS if opening == b"{" else MAX_ARRAY_ITEMS
            if separators + 1 >= maximum:
                raise ContractError(f"JSON container exceeds {maximum} entries")
            levels[-1] = (opening, separators + 1)


def _forbidden(character: str) -> bool:
    code = ord(character)
    return (unicodedata.category(character) == "Cc" or code == 0x7F or
            0xD800 <= code <= 0xDFFF or code in {0x061C, 0x200E, 0x200F,
                                                0x2028, 0x2029, 0xFEFF} or
            0x202A <= code <= 0x202E or 0x2066 <= code <= 0x2069)


def walk(value: object, depth: int = 1) -> None:
    if depth > MAX_DEPTH:
        raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
    if value is None or isinstance(value, bool):
        return
    if isinstance(value, int):
        if not MIN_I64 <= value <= MAX_I64:
            raise ContractError("integer outside signed int64")
        return
    if isinstance(value, str):
        if len(value.encode("utf-8")) > MAX_STRING_BYTES:
            raise ContractError("string exceeds UTF-8 byte limit")
        if any(_forbidden(character) for character in value):
            raise ContractError("string contains forbidden Unicode scalar")
        return
    if isinstance(value, list):
        if len(value) > MAX_ARRAY_ITEMS:
            raise ContractError("array exceeds item limit")
        for item in value:
            walk(item, depth + 1)
        return
    if not isinstance(value, dict) or len(value) > MAX_FIELDS:
        raise ContractError("expected bounded JSON object")
    for key, item in value.items():
        if not isinstance(key, str) or re.fullmatch(r"[a-z][a-z0-9_]*", key) is None:
            raise ContractError("invalid canonical object key")
        walk(item, depth + 1)


def canonical_json(value: object, maximum: int | None = None) -> bytes:
    try:
        walk(value)
        raw = json.dumps(value, ensure_ascii=False, sort_keys=True,
                         separators=(",", ":")).encode("utf-8")
    except ContractError:
        raise
    except (MemoryError, RecursionError, UnicodeError, ValueError) as error:
        raise ContractError(f"canonical JSON failed: {error}") from error
    if maximum is not None and len(raw) > maximum:
        raise ContractError(f"canonical JSON exceeds {maximum} bytes")
    return raw


def _pairs(pairs: list[tuple[str, object]]) -> dict[str, object]:
    result: dict[str, object] = {}
    for key, value in pairs:
        if key in result:
            raise ContractError("duplicate JSON key")
        result[key] = value
    return result


def _integer(text: str) -> int:
    if len(text) > 20:
        raise ContractError("integer outside signed int64")
    if re.fullmatch(r"0|-[1-9][0-9]*|[1-9][0-9]*", text) is None:
        raise ContractError("noncanonical JSON integer")
    value = int(text)
    if not MIN_I64 <= value <= MAX_I64:
        raise ContractError("integer outside signed int64")
    return value


def _number(_text: str) -> None:
    raise ContractError("floating or non-finite JSON number forbidden")


def decode_canonical(raw: bytes, maximum: int, label: str) -> object:
    if not isinstance(raw, bytes) or not 1 <= len(raw) <= maximum:
        raise ContractError(f"{label} byte length must be 1..{maximum}")
    try:
        _preflight(raw)
        value = json.loads(raw.decode("utf-8"), object_pairs_hook=_pairs,
                           parse_int=_integer, parse_float=_number,
                           parse_constant=_number)
        walk(value)
    except ContractError:
        raise
    except (json.JSONDecodeError, MemoryError, RecursionError, UnicodeError) as error:
        raise ContractError(f"invalid {label}: {error}") from error
    if canonical_json(value, maximum) != raw:
        raise ContractError(f"{label} is not exact compact canonical JSON")
    return value


def digest(domain: bytes, value: object, maximum: int | None = None) -> str:
    return hashlib.sha256(domain + canonical_json(value, maximum)).hexdigest()


def self_digest(domain: bytes, value: dict[str, object], field: str,
                maximum: int | None = None) -> str:
    preimage = dict(value)
    preimage[field] = ""
    return digest(domain, preimage, maximum)


def encode_base64url(raw: bytes) -> str:
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")


def decode_base64url(value: object, maximum: int, label: str) -> bytes:
    if not isinstance(value, str) or not value or "=" in value:
        raise ContractError(f"{label}: expected unpadded Base64URL")
    if len(value) > 4 * ((maximum + 2) // 3):
        raise ContractError(f"{label}: encoded bytes exceed bound")
    if re.fullmatch(r"[A-Za-z0-9_-]+", value) is None or len(value) % 4 == 1:
        raise ContractError(f"{label}: invalid unpadded Base64URL")
    try:
        raw = base64.b64decode(value + "=" * (-len(value) % 4),
                               altchars=b"-_", validate=True)
    except (binascii.Error, ValueError) as error:
        raise ContractError(f"{label}: invalid unpadded Base64URL") from error
    if not 1 <= len(raw) <= maximum or encode_base64url(raw) != value:
        raise ContractError(f"{label}: noncanonical or out of bounds")
    return raw
