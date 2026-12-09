#!/usr/bin/env python3
"""Prepare, or explicitly execute, one synthetic read-only release task.

Execution consumes provider budget. The fixed turn/token limits are not a hard
currency cap. The supplied executable is operator-trusted, not authenticated.
"""

import argparse
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import signal
import stat
import sys
import tempfile
import threading
from urllib.parse import urlsplit

from forge_runtime_model_validation_evidence import (
    FAILURE_STAGES, LIMITS, RESPONSE_SCHEMA, ValidationFailure, at_stage, canonical,
    fixture_digest, parse_stream,
    prepare_fixture, require, sha256, verify_evidence,
)
from forge_runtime_model_validation_process import ProcessFailure, run_process

MODEL = re.compile(r"[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}\Z")
PIN = re.compile(r"[0-9a-f]{64}\Z")
HOST = re.compile(r"[A-Za-z0-9.-]+\Z")
MAX_BINARY_BYTES = 256 * 1024 * 1024


class Parser(argparse.ArgumentParser):
    def error(self, _message):
        raise ValidationFailure("invalid_arguments", "configuration")


def arguments(argv):
    parser = Parser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("report", type=Path)
    parser.add_argument("--model", required=True)
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--binary-sha256")
    parser.add_argument("--execute", action="store_true")
    parser.add_argument("--acknowledge-provider-cost", action="store_true")
    parser.add_argument("--json-schema-output", action="store_true")
    return parser.parse_args(argv)


def validate_endpoint(value):
    require(isinstance(value, str) and 1 <= len(value) <= 2048
            and all(33 <= ord(char) <= 126 for char in value)
            and not any(char in value for char in "\\?#"), "invalid_endpoint")
    try:
        parts = urlsplit(value)
        host, port = parts.hostname, parts.port
    except ValueError:
        raise ValidationFailure("invalid_endpoint") from None
    require(parts.scheme in ("http", "https") and host and "@" not in parts.netloc
            and parts.path in ("/v1", "/v1/") and not parts.query and not parts.fragment,
            "invalid_endpoint")
    require(port is None or 1 <= port <= 65535, "invalid_endpoint")
    try:
        address = ipaddress.ip_address(host)
        loopback = address.is_loopback
    except ValueError:
        require(HOST.fullmatch(host) is not None and not host.startswith(".")
                and ".." not in host, "invalid_endpoint")
        loopback = host == "localhost"
    require((parts.scheme == "https" and port in (None, 443))
            or (parts.scheme == "http" and loopback), "invalid_endpoint")
    return value


def env_key():
    key = os.environ.get("OPENAI_API_KEY", "")
    require(key and key.strip() and len(key) <= 8192
            and all(33 <= ord(char) <= 126 for char in key), "invalid_credentials")
    return key


def _open_binary(path):
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    try:
        info = os.fstat(descriptor)
        require(stat.S_ISREG(info.st_mode) and 0 < info.st_size <= MAX_BINARY_BYTES,
                "invalid_binary")
        return os.fdopen(descriptor, "rb")
    except BaseException:
        os.close(descriptor)
        raise


def digest_file(path, destination=None):
    """Hash regular no-follow bytes, enforcing the cap during reads and copies."""
    digest = hashlib.sha256()
    total = 0
    with _open_binary(path) as source:
        while True:
            chunk = source.read(min(1024 * 1024, MAX_BINARY_BYTES + 1 - total))
            if not chunk:
                break
            total += len(chunk)
            require(total <= MAX_BINARY_BYTES, "binary_size_limit")
            digest.update(chunk)
            if destination is not None:
                destination.write(chunk)
    require(total > 0, "invalid_binary")
    return digest.hexdigest()


def base_report():
    return {"schema": "forge-runtime-model-validation/v1", "status": "running",
            "execution_requested": False, "scenario": "synthetic-release-inspection/v1",
            "binary_sha256": None, "fixture_sha256": None, "prompt_sha256": None,
            "result_sha256": None, "journal_sha256": None, "model": None,
            "endpoint_sha256": None, "limits": dict(LIMITS), "checks": {},
            "event_count": 0, "tool_counts": {}, "usage": None, "cost": None,
            "hard_spend_cap": False, "error_code": None,
            "response_profile": "text", "schema_sha256": None, "failure_stage": None,
            "package_manifest_modified": False, "model_identity_authenticated": False,
            "release_readiness_established": False, "publisher_authenticated": False,
            "os_sandbox": False, "cleanup_scope": "owned process group; best effort"}


def open_report(path):
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    try:
        return os.open(path, flags, 0o600)
    except FileExistsError:
        raise ValidationFailure("report_exists", "report_persistence") from None
    except OSError:
        raise ValidationFailure("report_create_failed", "report_persistence") from None


def write_report(descriptor, report):
    data = canonical(report) + b"\n"
    os.lseek(descriptor, 0, os.SEEK_SET)
    os.ftruncate(descriptor, 0)
    view = memoryview(data)
    while view:
        count = os.write(descriptor, view)
        if count <= 0:
            raise ValidationFailure("report_write_failed", "report_persistence")
        view = view[count:]
    os.fsync(descriptor)


def validate_options(args, report):
    require(MODEL.fullmatch(args.model) is not None, "invalid_model")
    endpoint = validate_endpoint(args.endpoint)
    require(args.execute == args.acknowledge_provider_cost, "execution_consent_required")
    require(args.binary_sha256 is None or PIN.fullmatch(args.binary_sha256) is not None,
            "invalid_binary_pin")
    require(not args.execute or args.binary_sha256 is not None, "binary_pin_required")
    digest = digest_file(args.binary)
    require(args.binary_sha256 is None or digest == args.binary_sha256,
            "binary_pin_mismatch")
    report.update({"execution_requested": args.execute, "model": args.model,
                   "endpoint_sha256": sha256(endpoint.encode("utf-8")),
                   "binary_sha256": digest,
                   "response_profile": "json_schema_v1" if args.json_schema_output else "text"})
    return endpoint


def verify_fixture(workspace, fixture):
    files = {}
    entries = list(workspace.iterdir())
    require({entry.name for entry in entries} == set(fixture["files"]), "fixture_changed")
    for entry in entries:
        require(not entry.is_symlink() and entry.is_file(), "fixture_changed")
        require(entry.stat().st_size == len(fixture["files"][entry.name]), "fixture_changed")
        files[entry.name] = entry.read_bytes()
    require(fixture_digest(files) == fixture["fixture_sha256"], "fixture_changed")


def copied_binary(args, directory, expected):
    installed = directory / "forge-runtime"
    with installed.open("xb") as destination:
        copied_digest = digest_file(args.binary, destination)
    installed.chmod(0o700)
    require(copied_digest == expected and digest_file(installed) == expected
            and digest_file(args.binary) == expected,
            "binary_changed")
    return installed


def prepare_response_schema(directory, fixture):
    if "response_format" not in fixture:
        return
    data = canonical(RESPONSE_SCHEMA)
    require(fixture["response_format"] == {"profile_version": 1,
            "schema_json": data.decode("utf-8")}, "response_schema_mismatch", "integrity")
    path = directory / "schema.json"
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(descriptor, "wb") as destination:
        destination.write(data)
    fixture["schema_path"] = path
    verify_response_schema(fixture)


def verify_response_schema(fixture):
    if "response_format" in fixture:
        path = fixture["schema_path"]
        require(path.stat().st_mode & 0o777 == 0o600
                and digest_file(path) == sha256(canonical(RESPONSE_SCHEMA)),
                "response_schema_changed", "integrity")


def agent_arguments(binary, state, workspace, model, fixture):
    result = [str(binary), "--state-dir", str(state), "--json", "-C", str(workspace),
              "agent", "--model", model, "--max-turns", "4", "--max-tool-calls", "8",
              "--max-output-tokens", "512"]
    if "response_format" in fixture:
        result.extend(["--response-schema", str(fixture["schema_path"])])
    return [*result, fixture["prompt"]]


def _process(stage, *args, **kwargs):
    try:
        return run_process(*args, **kwargs)
    except ProcessFailure as error:
        raise ValidationFailure(error.code, stage) from None


def execute_task(args, endpoint, directory, fixture, report):
    key = at_stage("configuration", env_key)
    binary = at_stage("integrity", copied_binary, args, directory, report["binary_sha256"])
    environment = {"PATH": "", "LANG": "C.UTF-8", "OPENAI_API_KEY": key,
                   "OPENAI_BASE_URL": endpoint}
    state, workspace = directory / "state", directory / "workspace"
    at_stage("integrity", verify_response_schema, fixture)
    process = at_stage("agent_process", _process, "agent_process",
                      agent_arguments(binary, state, workspace, args.model, fixture),
                      cwd=directory, env=environment, timeout=180)
    require(process.returncode == 0, "agent_process_failed", "agent_process")
    receipt, _events = parse_stream(process.stdout)
    query = at_stage("inspection_process", _process, "inspection_process",
                     [str(binary), "--state-dir", str(state), "--json", "run", "show",
                      receipt["run_id"]], cwd=directory,
                     env={"PATH": "", "LANG": "C.UTF-8"}, timeout=30)
    require(query.returncode == 0, "inspection_process_failed", "inspection_process")
    evidence = verify_evidence(process.stdout, query.stdout, fixture, args.model, endpoint)
    at_stage("integrity", verify_fixture, workspace, fixture)
    at_stage("integrity", verify_response_schema, fixture)
    require(digest_file(binary) == report["binary_sha256"]
            and digest_file(args.binary) == report["binary_sha256"], "binary_changed", "integrity")
    report.update(evidence)
    report["checks"].update({"fixture_unchanged": True, "binary_unchanged": True})
    if "response_format" in fixture:
        report["checks"]["response_schema_unchanged"] = True


def perform(args, descriptor, report):
    endpoint = at_stage("configuration", validate_options, args, report)
    with tempfile.TemporaryDirectory(prefix="forge-model-validation-") as temporary:
        directory = Path(temporary)
        fixture = at_stage("integrity", prepare_fixture, directory / "workspace",
                           args.json_schema_output)
        at_stage("integrity", prepare_response_schema, directory, fixture)
        report.update({key: fixture[key] for key in ("fixture_sha256", "prompt_sha256")})
        if args.json_schema_output:
            report["schema_sha256"] = sha256(canonical(RESPONSE_SCHEMA))
        if not args.execute:
            report["status"] = "not_executed"
            return
        # Persist the execution marker before any credential read or subprocess.
        at_stage("report_persistence", write_report, descriptor, report)
        at_stage("integrity", execute_task, args, endpoint, directory, fixture, report)
    # Temporary plaintext Hub and endpoint material must be gone before PASS.
    report["status"] = "passed"


def _failure(report, error, stage=None):
    if isinstance(error, (ValidationFailure, ProcessFailure)):
        code = error.code
        stage = getattr(error, "stage", None) or stage
        if isinstance(error, ProcessFailure) and stage is None:
            stage = "agent_process"
    else:
        code = error
    report.update({"status": "failed", "error_code": code,
                   "failure_stage": stage if stage in FAILURE_STAGES else "integrity"})


def _finalize_report(descriptor, report):
    try:
        at_stage("report_persistence", write_report, descriptor, report)
    except BaseException as error:
        interrupted = isinstance(error, KeyboardInterrupt) or (
            isinstance(error, ValidationFailure) and error.code == "interrupted")
        _failure(report, "interrupted" if interrupted
                 else "report_write_failed", "report_persistence")
        try:
            write_report(descriptor, report)
        except BaseException:
            # A failed final fsync must not leave a valid success artifact.
            try:
                os.ftruncate(descriptor, 0)
            except OSError:
                try:
                    os.pwrite(descriptor, b"INVALID\n", 0)
                except OSError:
                    pass


def _main(argv):
    descriptor, report = None, base_report()
    try:
        args = at_stage("configuration", arguments, argv)
        descriptor = at_stage("report_persistence", open_report, args.report)
        at_stage("report_persistence", write_report, descriptor, report)
        at_stage("integrity", perform, args, descriptor, report)
    except (ValidationFailure, ProcessFailure) as error:
        _failure(report, error)
    except KeyboardInterrupt:
        _failure(report, "interrupted")
    except Exception:
        _failure(report, "validation_failed")
    finally:
        if descriptor is not None:
            try:
                _finalize_report(descriptor, report)
            finally:
                os.close(descriptor)
    print("model validation: " + report["status"])
    if report["error_code"] is not None:
        print("error: " + report["error_code"], file=sys.stderr)
    return 0 if report["status"] in ("not_executed", "passed") else 1


def _interrupt(_number, _frame):
    raise KeyboardInterrupt


def main(argv=None):
    if threading.current_thread() is not threading.main_thread():
        return _main(argv)
    previous = signal.signal(signal.SIGTERM, _interrupt)
    try:
        return _main(argv)
    finally:
        signal.signal(signal.SIGTERM, previous)


if __name__ == "__main__":
    raise SystemExit(main())
