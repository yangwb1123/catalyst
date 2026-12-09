#!/usr/bin/env python3
"""Focused checker for the ADR-0138 authority-neutral graph projection."""

from __future__ import annotations

import argparse
import sys
from pathlib import Path

from planning_capability_owner_graph_snapshot_contract import (
    ContractError, decode_envelope, load_golden,
)
from planning_capability_owner_graph_snapshot_contract.constants import (
    CHECKED, MAX_ENVELOPE_BYTES,
)
from planning_capability_owner_graph_snapshot_contract.fixture import read_regular_bytes


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="validate one planning capability owner graph snapshot v1")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--golden", metavar="REPO_ROOT", type=Path)
    mode.add_argument("--file", metavar="ENVELOPE_JSON", type=Path)
    return parser


def _run(args: argparse.Namespace) -> None:
    if args.golden is not None:
        load_golden(args.golden.resolve())
    else:
        decode_envelope(read_regular_bytes(args.file, MAX_ENVELOPE_BYTES, "ADR-0138 envelope"))
    print(CHECKED)


def main(argv: list[str] | None = None) -> int:
    try:
        _run(_parser().parse_args(argv))
    except (ContractError, OSError) as error:
        print(f"planning owner graph snapshot v1: ERROR: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
