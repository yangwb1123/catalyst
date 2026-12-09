"""Bounded canonical JSON helpers shared with the ATS prerequisite."""

from authorized_transaction_spec_contract.codec import (
    ContractError, bounded_deepcopy as _bounded_deepcopy,
    canonical_json as _canonical_json,
    decode_canonical_json as _decode_canonical_json, exact_object,
    read_bounded_file,
)

from .constants import (
    MAX_ARRAY_ITEMS, MAX_CLOSURE_BYTES, MAX_DEPTH, MAX_FIELDS, MAX_JSON_NODES,
    MAX_STRING_BYTES,
)


def _precheck_value_nodes(value: object) -> None:
    pending, nodes = [(value, 1)], 0
    while pending:
        node, depth = pending.pop()
        if depth > MAX_DEPTH:
            raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
        nodes += 1
        if nodes > MAX_JSON_NODES:
            raise ContractError(f"JSON exceeds {MAX_JSON_NODES} aggregate nodes")
        if type(node) is list:
            if len(node) > MAX_ARRAY_ITEMS:
                raise ContractError(f"array exceeds {MAX_ARRAY_ITEMS} items")
            pending.extend((child, depth + 1) for child in node)
        elif type(node) is dict:
            if len(node) > MAX_FIELDS:
                raise ContractError(f"object exceeds {MAX_FIELDS} fields")
            pending.extend((child, depth + 1) for child in node.values())


def canonical_json(value: object, maximum: int = MAX_CLOSURE_BYTES) -> bytes:
    """Encode under this contract's 48 MiB closure ceiling by default."""
    _precheck_value_nodes(value)
    encoded = _canonical_json(value, maximum)
    _precheck_structure(encoded.decode("utf-8"))
    return encoded


def bounded_deepcopy(value: object, maximum: int) -> object:
    canonical_json(value, maximum)
    return _bounded_deepcopy(value, maximum)


def measure_json(value: object, maximum: int) -> int:
    return len(canonical_json(value, maximum))


def _mark_content(stack: list[list[object]]) -> None:
    if stack:
        stack[-1][2] = True


def _count_item(stack: list[list[object]]) -> None:
    if not stack:
        return
    stack[-1][1] += 1
    limit = MAX_ARRAY_ITEMS if stack[-1][0] == "[" else MAX_FIELDS
    if stack[-1][1] >= limit:
        label = "array" if stack[-1][0] == "[" else "object"
        raise ContractError(f"JSON {label} exceeds {limit} members")


def _precheck_structure(text: str) -> None:
    stack: list[list[object]] = []
    in_string, escaped, string_bytes = False, False, 0
    nodes = 1
    for character in text:
        if in_string:
            if escaped:
                escaped = False
                string_bytes += 1
            elif character == "\\":
                escaped = True
            elif character == '"':
                in_string = False
            else:
                string_bytes += len(character.encode("utf-8"))
            if string_bytes > MAX_STRING_BYTES:
                raise ContractError(f"string exceeds {MAX_STRING_BYTES} UTF-8 bytes")
        elif character == '"':
            _mark_content(stack)
            in_string, string_bytes = True, 0
        elif character in "[{":
            nodes += 1
            _mark_content(stack)
            stack.append([character, 0, False])
            if len(stack) > MAX_DEPTH:
                raise ContractError(f"JSON depth exceeds {MAX_DEPTH}")
        elif character in "]}":
            if stack:
                stack.pop()
        elif character == ",":
            nodes += 1
            _count_item(stack)
        elif not character.isspace():
            _mark_content(stack)
        if nodes > MAX_JSON_NODES:
            raise ContractError(f"JSON exceeds {MAX_JSON_NODES} aggregate nodes")


def decode_canonical_json(raw: bytes, maximum: int) -> object:
    """Decode only after cheap depth, width, and string bounds are enforced."""
    if type(raw) is not bytes:
        raise ContractError("input must be exact bytes")
    if type(maximum) is not int or maximum < 1 or not 1 <= len(raw) <= maximum:
        raise ContractError("input byte length must use a positive configured ceiling")
    try:
        text = raw.decode("utf-8")
    except UnicodeError as error:
        raise ContractError(f"invalid UTF-8 JSON: {error}") from error
    _precheck_structure(text)
    del text
    return _decode_canonical_json(raw, maximum)

__all__ = [
    "ContractError", "bounded_deepcopy", "canonical_json", "decode_canonical_json",
    "exact_object", "measure_json", "read_bounded_file",
]
