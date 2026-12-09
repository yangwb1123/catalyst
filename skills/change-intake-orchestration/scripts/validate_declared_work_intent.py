#!/usr/bin/env python3
"""Validate one exact caller-supplied sealed WorkIntent v1 declaration."""

import sys

MAX_DIAGNOSTIC_BYTES = 512
STARTUP_DIAGNOSTIC = (
    b"change-intake WorkIntent validation rejected: isolated no-bytecode "
    b"Python (-I -B) is required\n"
)


def _write_startup_diagnostic(raw: bytes) -> None:
    """Write bounded startup diagnostics without importing another module."""
    if not isinstance(raw, bytes) or len(raw) > MAX_DIAGNOSTIC_BYTES:
        return
    stream = getattr(getattr(sys.stderr, "buffer", None), "raw", None)
    if stream is None:
        return
    offset = 0
    while offset < len(raw):
        try:
            written = stream.write(raw[offset:])
        except (OSError, ValueError):
            return
        remaining = len(raw) - offset
        if (isinstance(written, bool) or not isinstance(written, int) or
                written <= 0 or written > remaining):
            return
        offset += written


if not sys.flags.isolated or not sys.flags.dont_write_bytecode:
    _write_startup_diagnostic(STARTUP_DIAGNOSTIC)
    raise SystemExit(1)

import importlib.util
import os
from pathlib import Path
from types import ModuleType

MAX_RECORD_BYTES = 262_144
USAGE = "validate_declared_work_intent.py < canonical-work-intent-v1.json"
USAGE_DIAGNOSTIC = ("usage: " + USAGE + "\n").encode("ascii")
REJECTION_DIAGNOSTIC = b"change-intake WorkIntent validation rejected\n"
SUCCESS = (
    "STRUCTURALLY_VALID_DECLARED_WORK_INTENT_V1 (exact caller-supplied declaration "
    "only; no origin authentication, reference resolution, G0, routing, Run or "
    "RunJournal existence, lifecycle, approval, authentication, authority, completion, "
    "effect, execution, freshness, materiality, ownership, permission, persistence, "
    "scope, or truth attestation)"
)
CONTRACT_MODULE = "_forgeos_bundled_work_intent_contract_v1"
_contract_module: ModuleType | None = None


class AdapterError(ValueError):
    """A stable portable-adapter rejection."""


def _write_diagnostic(raw: bytes) -> None:
    """Best-effort bounded unbuffered diagnostic; write failure never changes exit."""
    if not isinstance(raw, bytes) or len(raw) > MAX_DIAGNOSTIC_BYTES:
        return
    offset = 0
    while offset < len(raw):
        try:
            written = os.write(2, raw[offset:])
        except OSError:
            return
        remaining = len(raw) - offset
        if (isinstance(written, bool) or not isinstance(written, int) or
                written <= 0 or written > remaining):
            return
        offset += written


def _purge_contract_modules() -> None:
    prefix = CONTRACT_MODULE + "."
    for name in tuple(sys.modules):
        if name == CONTRACT_MODULE or name.startswith(prefix):
            sys.modules.pop(name, None)


def _load_contract() -> ModuleType:
    global _contract_module
    if _contract_module is not None:
        return _contract_module
    package = Path(__file__).resolve().parent / "_vendor/work_intent_contract"
    specification = importlib.util.spec_from_file_location(
        CONTRACT_MODULE, package / "__init__.py",
        submodule_search_locations=[str(package)],
    )
    if specification is None or specification.loader is None:
        raise AdapterError("bundled contract loader is unavailable")
    _purge_contract_modules()
    module = importlib.util.module_from_spec(specification)
    sys.modules[CONTRACT_MODULE] = module
    try:
        specification.loader.exec_module(module)
    except BaseException as error:
        _purge_contract_modules()
        raise AdapterError("bundled contract could not be loaded") from error
    _contract_module = module
    return module


def _read_work_intent() -> bytes:
    stream = getattr(sys.stdin, "buffer", None)
    if stream is None:
        raise AdapterError("stdin binary stream is unavailable")
    raw = bytearray()
    while True:
        try:
            chunk = stream.read(min(65_536, MAX_RECORD_BYTES + 1 - len(raw)))
        except BlockingIOError as error:
            raise AdapterError("stdin did not reach EOF") from error
        if chunk is None or not isinstance(chunk, bytes):
            raise AdapterError("stdin did not return complete bytes through EOF")
        if not chunk:
            return bytes(raw)
        raw.extend(chunk)
        if len(raw) > MAX_RECORD_BYTES:
            raise AdapterError("WorkIntent exceeds its byte bound")


def validate(raw: bytes) -> None:
    """Validate exact supplied bytes without authoring or normalizing a declaration."""
    contract = _load_contract()
    if contract.SUCCESS_MARKER != SUCCESS:
        raise AdapterError("bundled success marker drifted")
    contract.decode_work_intent(raw)


def _write_all(raw: bytes) -> None:
    offset = 0
    while offset < len(raw):
        try:
            written = os.write(1, raw[offset:])
        except OSError as error:
            raise AdapterError("stdout write failed") from error
        remaining = len(raw) - offset
        if (isinstance(written, bool) or not isinstance(written, int) or
                written <= 0 or written > remaining):
            raise AdapterError("stdout made no forward progress")
        offset += written


def main(argv: list[str]) -> int:
    if argv:
        _write_diagnostic(USAGE_DIAGNOSTIC)
        return 2
    try:
        validate(_read_work_intent())
        _write_all((SUCCESS + "\n").encode("ascii"))
    except Exception:
        _write_diagnostic(REJECTION_DIAGNOSTIC)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
