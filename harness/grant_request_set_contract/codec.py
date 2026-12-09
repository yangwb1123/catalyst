"""Bounded canonical JSON helpers for GrantRequestSet v1."""

from authorized_transaction_spec_contract.codec import (
    ContractError, bounded_deepcopy as _bounded_deepcopy,
    canonical_json as _canonical_json, decode_canonical_json as _decode_canonical_json,
    exact_object, read_bounded_file,
)

from .constants import (
    MAX_ARRAY_ITEMS, MAX_DEPTH, MAX_FIELDS, MAX_JSON_NODES, MAX_SET_BYTES,
    MAX_STRING_BYTES,
)


def _precheck_value(value: object) -> None:
    pending, seen, nodes = [(value, 1)], set(), 0
    while pending:
        node, depth = pending.pop()
        if depth > MAX_DEPTH:
            raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
        nodes += 1
        if nodes > MAX_JSON_NODES:
            raise ContractError(f"JSON exceeds {MAX_JSON_NODES} aggregate nodes")
        if type(node) is str and len(node.encode("utf-8")) > MAX_STRING_BYTES:
            raise ContractError(f"string exceeds {MAX_STRING_BYTES} UTF-8 bytes")
        if type(node) not in (list, dict):
            continue
        identity = id(node)
        if identity in seen:
            raise ContractError("JSON containers must be an acyclic unaliased tree")
        seen.add(identity)
        limit = MAX_ARRAY_ITEMS if type(node) is list else MAX_FIELDS
        if len(node) > limit:
            raise ContractError(f"JSON container exceeds {limit} members")
        children = node if type(node) is list else node.values()
        pending.extend((child, depth + 1) for child in children)


def _count_member(stack: list[list[object]]) -> None:
    if not stack:
        return
    stack[-1][1] += 1
    limit = MAX_ARRAY_ITEMS if stack[-1][0] == "[" else MAX_FIELDS
    if stack[-1][1] >= limit:
        raise ContractError(f"JSON container exceeds {limit} members")


def _precheck_text(text: str) -> None:
    stack, nodes = [], 1
    in_string, escaped, string_bytes = False, False, 0
    for character in text:
        if in_string:
            if escaped:
                escaped, string_bytes = False, string_bytes + 1
            elif character == "\\":
                escaped = True
            elif character == '"':
                in_string = False
            else:
                string_bytes += len(character.encode("utf-8"))
            if string_bytes > MAX_STRING_BYTES:
                raise ContractError(f"string exceeds {MAX_STRING_BYTES} UTF-8 bytes")
        elif character == '"':
            in_string, string_bytes = True, 0
        elif character in "[{":
            nodes += 1
            stack.append([character, 0])
            if len(stack) > MAX_DEPTH:
                raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
        elif character in "]}":
            if stack:
                stack.pop()
        elif character == ",":
            nodes += 1
            _count_member(stack)
        if nodes > MAX_JSON_NODES:
            raise ContractError(f"JSON exceeds {MAX_JSON_NODES} aggregate nodes")


def canonical_json(value: object, maximum: int = MAX_SET_BYTES) -> bytes:
    _precheck_value(value)
    encoded = _canonical_json(value, maximum)
    _precheck_text(encoded.decode("utf-8"))
    return encoded


def bounded_deepcopy(value: object, maximum: int) -> object:
    canonical_json(value, maximum)
    return _bounded_deepcopy(value, maximum)


def decode_canonical_json(raw: bytes, maximum: int = MAX_SET_BYTES) -> object:
    if type(raw) is not bytes or not 1 <= len(raw) <= maximum:
        raise ContractError("input must be non-empty exact bytes within its ceiling")
    try:
        text = raw.decode("utf-8")
    except UnicodeError as error:
        raise ContractError(f"invalid UTF-8 JSON: {error}") from error
    _precheck_text(text)
    return _decode_canonical_json(raw, maximum)


__all__ = [
    "ContractError", "bounded_deepcopy", "canonical_json", "decode_canonical_json",
    "exact_object", "read_bounded_file",
]

