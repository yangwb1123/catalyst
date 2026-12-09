#!/usr/bin/env python3
"""Focused checker for authority-neutral GrantRequestSet v1."""

from __future__ import annotations

import argparse
import sys
from pathlib import Path

from grant_request_set_contract import ContractError, decode_request_set, load_golden
from grant_request_set_contract.codec import read_bounded_file
from grant_request_set_contract.constants import MAX_SET_BYTES, SUCCESS_MARKER


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="validate one structural GrantRequestSet v1")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--golden", metavar="REPO_ROOT", type=Path)
    mode.add_argument("--file", metavar="GRANT_REQUEST_SET_JSON", type=Path)
    return parser


def _run(args: argparse.Namespace) -> None:
    if args.golden is not None:
        load_golden(args.golden.resolve())
    else:
        raw = read_bounded_file(args.file, "GrantRequestSet", MAX_SET_BYTES)
        decode_request_set(raw)
    print(SUCCESS_MARKER)


def main(argv: list[str] | None = None) -> int:
    try:
        _run(_parser().parse_args(argv))
    except (ContractError, OSError) as error:
        print(f"GrantRequestSet v1: ERROR: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

