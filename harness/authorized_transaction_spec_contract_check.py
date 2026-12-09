#!/usr/bin/env python3
"""Focused checker for unsigned AuthorizedTransactionSpec projection v1."""

from __future__ import annotations

import argparse
import sys
from pathlib import Path

from authorized_transaction_spec_contract import ContractError, load_golden
from authorized_transaction_spec_contract.closure import decode_projection_closure
from authorized_transaction_spec_contract.codec import read_bounded_file
from authorized_transaction_spec_contract.constants import (
    MAX_CLOSURE_BYTES,
    SUCCESS_MARKER,
)


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="validate one authority-neutral unsigned ATS projection closure")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--golden", metavar="REPO_ROOT", type=Path)
    mode.add_argument("--file", metavar="PROJECTION_CLOSURE_JSON", type=Path)
    return parser


def _run(args: argparse.Namespace) -> None:
    if args.golden is not None:
        load_golden(args.golden.resolve())
    else:
        raw = read_bounded_file(
            args.file, "unsigned ATS projection closure", MAX_CLOSURE_BYTES)
        decode_projection_closure(raw)
    print(SUCCESS_MARKER)


def main(argv: list[str] | None = None) -> int:
    try:
        _run(_parser().parse_args(argv))
    except (ContractError, OSError) as error:
        print(f"unsigned ATS structural projection v1: ERROR: {error}",
              file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
