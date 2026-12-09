"""Bounded exact canonical JSON for the unsigned ATS projection closure."""

from __future__ import annotations

import copy
import json
import re
from pathlib import Path

from kernel_operational_contract.codec import read_bounded_file as _read_bounded_file

from .constants import (
    MAX_ARRAY_ITEMS, MAX_CLOSURE_BYTES, MAX_DEPTH, MAX_FIELDS, MAX_I64,
    MAX_STRING_BYTES, MIN_I64,
)


class ContractError(ValueError):
    """Caller-supplied bytes or values violate the frozen contract."""


_KEY_RE = re.compile(r"[a-z][a-z0-9_]*\Z")
_FORBIDDEN_RE = re.compile(
    "[\\x00-\\x1f\\x7f-\\x9f\\ud800-\\udfff\\u061c\\u200e\\u200f"
    "\\u2028\\u2029\\u202a-\\u202e\\u2066-\\u2069]"
)


def _consume(remaining: list[int], amount: int) -> None:
    if amount < 0 or amount > remaining[0]:
        raise ContractError("canonical JSON exceeds its configured byte ceiling")
    remaining[0] -= amount


def _string_size(value: str) -> int:
    if _FORBIDDEN_RE.search(value):
        raise ContractError("string contains a forbidden Unicode scalar")
    try:
        encoded = value.encode("utf-8")
    except UnicodeEncodeError as error:
        raise ContractError("string is not Unicode scalar text") from error
    if len(encoded) > MAX_STRING_BYTES:
        raise ContractError(f"string exceeds {MAX_STRING_BYTES} UTF-8 bytes")
    return 2 + len(encoded) + value.count('"') + value.count("\\")


def _measure_object(value: dict, depth: int, remaining: list[int]) -> None:
    if len(value) > MAX_FIELDS:
        raise ContractError(f"object exceeds {MAX_FIELDS} fields")
    _consume(remaining, 2)
    for index, (key, child) in enumerate(value.items()):
        if type(key) is not str or _KEY_RE.fullmatch(key) is None:
            raise ContractError("object key must be exact ASCII snake_case")
        if index:
            _consume(remaining, 1)
        _consume(remaining, _string_size(key) + 1)
        _measure_node(child, depth + 1, remaining)


def _measure_array(value: list, depth: int, remaining: list[int]) -> None:
    if len(value) > MAX_ARRAY_ITEMS:
        raise ContractError(f"array exceeds {MAX_ARRAY_ITEMS} items")
    _consume(remaining, 2)
    for index, child in enumerate(value):
        if index:
            _consume(remaining, 1)
        _measure_node(child, depth + 1, remaining)


def _measure_node(value: object, depth: int, remaining: list[int]) -> None:
    if depth > MAX_DEPTH:
        raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
    if value is None:
        _consume(remaining, 4)
    elif type(value) is bool:
        _consume(remaining, 4 if value else 5)
    elif type(value) is int:
        if not MIN_I64 <= value <= MAX_I64:
            raise ContractError("integer is outside signed int64")
        _consume(remaining, len(str(value)))
    elif type(value) is str:
        _consume(remaining, _string_size(value))
    elif type(value) is list:
        _measure_array(value, depth, remaining)
    elif type(value) is dict:
        _measure_object(value, depth, remaining)
    else:
        raise ContractError(f"unsupported JSON value {type(value).__name__}")


def measure_json(value: object, maximum: int) -> int:
    if type(maximum) is not int or maximum < 1:
        raise ContractError("byte ceiling must be a positive integer")
    remaining = [maximum]
    try:
        _measure_node(value, 1, remaining)
    except ContractError:
        raise
    except (MemoryError, RecursionError, UnicodeError, ValueError) as error:
        raise ContractError(f"JSON tree validation failed: {error}") from error
    return maximum - remaining[0]


def canonical_json(value: object, maximum: int = MAX_CLOSURE_BYTES) -> bytes:
    measured = measure_json(value, maximum)
    try:
        encoded = json.dumps(value, ensure_ascii=False, sort_keys=True,
                             separators=(",", ":")).encode("utf-8")
    except (MemoryError, RecursionError, UnicodeError, ValueError) as error:
        raise ContractError(f"canonical JSON failed: {error}") from error
    if len(encoded) != measured:
        raise ContractError("canonical JSON measurement drifted")
    return encoded


def bounded_deepcopy(value: object, maximum: int) -> object:
    measure_json(value, maximum)
    try:
        return copy.deepcopy(value)
    except (MemoryError, RecursionError, TypeError, ValueError) as error:
        raise ContractError(f"bounded JSON copy failed: {error}") from error


def _pairs(values: list[tuple[str, object]]) -> dict[str, object]:
    result: dict[str, object] = {}
    for key, value in values:
        if key in result:
            raise ContractError(f"duplicate JSON key {key!r}")
        result[key] = value
    return result


def _integer(raw: str) -> int:
    digits = raw[1:] if raw.startswith("-") else raw
    if len(digits) > 19:
        raise ContractError("integer is outside signed int64")
    value = int(raw)
    if not MIN_I64 <= value <= MAX_I64:
        raise ContractError("integer is outside signed int64")
    return value


def _reject_number(raw: str) -> None:
    raise ContractError(f"non-integer JSON number {raw!r} is forbidden")


def _require_byte_count(size: int, maximum: int) -> None:
    if type(size) is not int or type(maximum) is not int or maximum < 1:
        raise ContractError("input byte bound must use positive exact integers")
    if not 1 <= size <= maximum:
        raise ContractError(f"input byte length must be 1..{maximum}")


def _precheck_depth(text: str) -> None:
    depth, in_string, escaped = 0, False, False
    for character in text:
        if in_string:
            if escaped:
                escaped = False
            elif character == "\\":
                escaped = True
            elif character == '"':
                in_string = False
        elif character == '"':
            in_string = True
        elif character in "[{":
            depth += 1
            if depth > MAX_DEPTH:
                raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
        elif character in "]}":
            depth -= 1


def decode_canonical_json(raw: bytes, maximum: int) -> object:
    if type(raw) is not bytes:
        raise ContractError("input must be exact bytes")
    _require_byte_count(len(raw), maximum)
    try:
        text = raw.decode("utf-8")
        _precheck_depth(text)
        value = json.loads(text, object_pairs_hook=_pairs, parse_int=_integer,
                           parse_float=_reject_number, parse_constant=_reject_number)
    except ContractError:
        raise
    except (MemoryError, RecursionError, UnicodeError, ValueError) as error:
        raise ContractError(f"invalid UTF-8 JSON: {error}") from error
    if canonical_json(value, maximum) != raw:
        raise ContractError("input is not exact compact canonical JSON")
    return value


def read_bounded_file(path: Path, label: str, maximum: int) -> bytes:
    try:
        return _read_bounded_file(path, label, maximum)
    except ValueError as error:
        raise ContractError(str(error)) from error


def exact_object(value: object, fields: set[str], label: str) -> dict[str, object]:
    if type(value) is not dict or set(value) != fields:
        raise ContractError(f"{label} must have exact fields")
    return value
