"""Closed shape and scalar helpers for ADR-0138."""

from __future__ import annotations

import re

from .codec import ContractError
from .constants import MAX_IDENTIFIER_BYTES

_HASH = re.compile(r"[0-9a-f]{64}")
_IDENTIFIER = re.compile(r"[a-z0-9][a-z0-9._:/-]*")
_PATH = re.compile(r"[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*")


def exact_object(value: object, fields: set[str], label: str) -> dict[str, object]:
    if not isinstance(value, dict):
        raise ContractError(f"{label}: expected object")
    unknown, missing = set(value) - fields, fields - set(value)
    if unknown or missing:
        raise ContractError(f"{label}: unknown={sorted(unknown)} missing={sorted(missing)}")
    return value


def exact_list(value: object, count: int, label: str) -> list[object]:
    if not isinstance(value, list) or len(value) != count:
        raise ContractError(f"{label}: expected exactly {count} items")
    return value


def bounded_list(value: object, maximum: int, label: str,
                 minimum: int = 0) -> list[object]:
    if not isinstance(value, list) or not minimum <= len(value) <= maximum:
        raise ContractError(f"{label}: expected {minimum}..{maximum} items")
    return value


def fixed(value: object, expected: object, label: str) -> None:
    if type(value) is not type(expected) or value != expected:
        raise ContractError(f"{label}: expected fixed value {expected!r}")


def text(value: object, label: str, maximum: int = 16_384) -> str:
    if not isinstance(value, str) or not value or len(value.encode("utf-8")) > maximum:
        raise ContractError(f"{label}: expected bounded nonempty text")
    return value


def hash_value(value: object, label: str) -> str:
    item = text(value, label, 64)
    if _HASH.fullmatch(item) is None:
        raise ContractError(f"{label}: expected lowercase SHA-256")
    return item


def identifier(value: object, label: str) -> str:
    item = text(value, label, MAX_IDENTIFIER_BYTES)
    if _IDENTIFIER.fullmatch(item) is None:
        raise ContractError(f"{label}: invalid identifier")
    return item


def path(value: object, label: str) -> str:
    item = text(value, label, 16_384)
    if (_PATH.fullmatch(item) is None or item.startswith("/") or
            any(part in {"", ".", ".."} for part in item.split("/"))):
        raise ContractError(f"{label}: invalid repository-relative path")
    return item


def integer(value: object, low: int, high: int, label: str) -> int:
    if isinstance(value, bool) or not isinstance(value, int) or not low <= value <= high:
        raise ContractError(f"{label}: expected integer in {low}..{high}")
    return value


def sorted_unique(values: list[str], label: str) -> None:
    encoded = [value.encode("utf-8") for value in values]
    if encoded != sorted(encoded) or len(encoded) != len(set(encoded)):
        raise ContractError(f"{label}: must be raw-UTF-8 sorted unique")
