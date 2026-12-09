"""Collect bounded, offline license declarations and raw source notice material.

This is a source-corpus inventory, not a binary SBOM or legal clearance. Cargo's
normal/build tree includes build dependencies and proc macros. A matched notice
file can describe source that was not compiled into the packaged executable.
"""
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import selectors
import stat
import subprocess
import time

MAX_PACKAGES = 512
MAX_FILE_BYTES = 1024 * 1024
MAX_TOTAL_BYTES = 16 * 1024 * 1024
MAX_SCAN_ENTRIES = 65536
REGISTRY = "registry+https://github.com/rust-lang/crates.io-index"
INVENTORY_FILE = "license-inventory.json"
NOTICES_FILE = "THIRD_PARTY_NOTICES.txt"
_NOTICE = re.compile(r"(?:licen[cs]e|unlicen[cs]e|notices?|copying|copyright)(?:$|[-._])", re.I)
_PACKAGE = re.compile(r"([A-Za-z0-9_-]+) v([A-Za-z0-9.+_-]+)")


def _hash(data):
    return hashlib.sha256(data).hexdigest()


def _relative(value):
    if not isinstance(value, str) or not value or "\\" in value:
        raise ValueError("invalid source-relative notice path")
    path = PurePosixPath(value)
    if path.is_absolute() or any(part in ("", ".", "..") for part in value.split("/")):
        raise ValueError("notice path escapes its source package")
    if any(ord(character) < 32 or ord(character) == 127 for character in value):
        raise ValueError("notice path contains control characters")
    return path.as_posix()


def _tree_identity(line):
    fields = line.split(" (")
    match = _PACKAGE.fullmatch(fields[0])
    if not match:
        raise ValueError("unrecognized Cargo dependency tree row")
    location = None
    seen = set()
    for suffix in fields[1:]:
        if not suffix.endswith(")"):
            raise ValueError("unrecognized Cargo dependency qualifier")
        value = suffix[:-1]
        if value in seen:
            raise ValueError("duplicate Cargo dependency qualifier")
        seen.add(value)
        if value not in ("proc-macro", "*"):
            if location is not None or not Path(value).is_absolute():
                raise ValueError("unsupported Cargo dependency source qualifier")
            location = value
    return match.groups(), location


def select_packages(metadata, tree_text):
    """Resolve exact tree identities against metadata; never export opaque IDs."""
    candidates = {}
    for package in metadata["packages"]:
        key = package["name"], package["version"]
        candidates.setdefault(key, []).append(package)
    selected = {}
    for line in tree_text.splitlines():
        if not line:
            continue
        key, location = _tree_identity(line)
        matches = candidates.get(key, [])
        if len(matches) != 1:
            raise ValueError("Cargo dependency identity is missing or ambiguous")
        package = matches[0]
        source = package.get("source")
        if source not in (None, REGISTRY):
            raise ValueError("unsupported dependency source; offline review required")
        expected = str(Path(package["manifest_path"]).parent) if source is None else None
        if location != expected:
            raise ValueError("Cargo dependency source location does not match metadata")
        selected[key] = package
        if len(selected) > MAX_PACKAGES:
            raise ValueError("dependency package count exceeds limit")
    if not selected:
        raise ValueError("Cargo dependency selection is empty")
    return [selected[key] for key in sorted(selected)]


def _open_directory(path):
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    descriptor = os.open("/", flags)
    try:
        for part in path.absolute().parts[1:]:
            if part in (".", ".."):
                raise ValueError("invalid source directory path")
            child = os.open(part, flags, dir_fd=descriptor)
            os.close(descriptor)
            descriptor = child
        return descriptor
    except BaseException:
        os.close(descriptor)
        raise


def _regular_bytes(path, budget):
    directory = _open_directory(path.parent)
    try:
        descriptor = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
                             dir_fd=directory)
    finally:
        os.close(directory)
    with os.fdopen(descriptor, "rb") as source:
        info = os.fstat(source.fileno())
        if not stat.S_ISREG(info.st_mode):
            raise ValueError("notice source must be a regular non-symlink file")
        if info.st_size > MAX_FILE_BYTES:
            raise ValueError("notice source file exceeds byte limit")
        remaining = MAX_TOTAL_BYTES - budget["bytes"]
        if info.st_size > remaining:
            raise ValueError("source notice corpus exceeds total byte limit")
        data = source.read(min(MAX_FILE_BYTES, remaining) + 1)
    if len(data) > MAX_FILE_BYTES:
        raise ValueError("notice source file exceeds byte limit")
    if len(data) > remaining:
        raise ValueError("source notice corpus exceeds total byte limit")
    try:
        data.decode("utf-8")
    except UnicodeDecodeError:
        raise ValueError("notice source is not valid UTF-8") from None
    budget["bytes"] += len(data)
    return data


def _notice_paths(root, budget):
    pending = [root]
    found = set()
    while pending:
        directory = pending.pop()
        descriptor = _open_directory(directory)
        try:
            with os.scandir(descriptor) as entries:
                for entry in entries:
                    budget["entries"] += 1
                    if budget["entries"] > MAX_SCAN_ENTRIES:
                        raise ValueError("source package scan exceeds entry limit")
                    path = directory / entry.name
                    mode = entry.stat(follow_symlinks=False).st_mode
                    if stat.S_ISDIR(mode):
                        pending.append(path)
                    elif not stat.S_ISREG(mode):
                        raise ValueError("source package contains a symlink or special file")
                    elif _NOTICE.match(path.name):
                        found.add(_relative(path.relative_to(root).as_posix()))
        finally:
            os.close(descriptor)
    return found


def _declared_path(root, value):
    if value is None:
        return None
    path = Path(value)
    if path.is_absolute():
        try:
            value = path.relative_to(root).as_posix()
        except ValueError:
            raise ValueError("declared license file escapes its source package") from None
    return _relative(value)


def _raw_notice(path, relative, budget):
    data = _regular_bytes(path, budget)
    return {"path": relative, "bytes": len(data), "sha256": _hash(data),
            "text": data.decode("utf-8")}


def _manifest_root(package):
    manifest = Path(package["manifest_path"])
    descriptor = _open_directory(manifest.parent)
    try:
        mode = os.stat(manifest.name, dir_fd=descriptor, follow_symlinks=False).st_mode
        if not stat.S_ISREG(mode):
            raise ValueError("dependency manifest must be a regular non-symlink file")
    finally:
        os.close(descriptor)
    return manifest.parent


def _sqlite_notice(root, budget):
    relative = "sqlite3/sqlite3.h"
    path = root / relative
    if not path.exists():
        return []
    data = _regular_bytes(path, budget)
    end = data.find(b"*/") + 2
    if not data.startswith(b"/*") or end < 2:
        raise ValueError("SQLite source header has no initial comment")
    excerpt = data[:end]
    return [{"path": relative, "source_bytes": len(data),
             "source_sha256": _hash(data), "byte_start": 0, "byte_end": end,
             "bytes": len(excerpt), "sha256": _hash(excerpt),
             "text": excerpt.decode("utf-8")}]


def collect_package_materials(package, budget=None):
    """Read candidate source notice files with bounded traversal and exact bytes."""
    budget = {"bytes": 0, "entries": 0} if budget is None else budget
    root = _manifest_root(package)
    source = package.get("source")
    if source not in (None, REGISTRY):
        raise ValueError("unsupported dependency source; offline review required")
    declared = _declared_path(root, package.get("license_file"))
    paths = _notice_paths(root, budget) if source is not None else set()
    if declared is not None:
        paths.add(declared)
    notices = [_raw_notice(root / path, path, budget) for path in sorted(paths)]
    if source is not None and not notices:
        raise ValueError("registry dependency has no notice material")
    sqlite = package["name"] == "libsqlite3-sys"
    embedded = _sqlite_notice(root, budget) if sqlite else []
    gaps = []
    if sqlite:
        gaps.append("SQLite embedded source notice is a candidate; native licensing review remains open")
        if not embedded:
            gaps.append("SQLite embedded source header notice was not collected")
    return {"name": package["name"], "version": package["version"],
            "source": source if source is not None else "workspace",
            "license_declared": package.get("license"),
            "license_file_declared": declared, "notices": notices,
            "embedded_notices": embedded, "native_review_gaps": gaps}


def _without_text(value):
    if isinstance(value, dict):
        return {key: _without_text(item) for key, item in value.items() if key != "text"}
    if isinstance(value, list):
        return [_without_text(item) for item in value]
    return value


def _render_notice(package, notice, embedded=False):
    label = "EMBEDDED SOURCE EXCERPT" if embedded else "RAW SOURCE NOTICE FILE"
    heading = (f"\n===== {package['name']} {package['version']} / {notice['path']} =====\n"
               f"{label}; UTF-8 bytes={notice['bytes']}; SHA-256={notice['sha256']}\n")
    if embedded:
        heading += f"Source byte range [{notice['byte_start']}, {notice['byte_end']})\n"
    return heading + "----- BEGIN ORIGINAL TEXT -----\n" + notice["text"] + "\n----- END ORIGINAL TEXT -----\n"


def render_materials(packages, target, cargo_lock_sha256):
    """Produce deterministic declaration inventory and qualified original text."""
    if not packages or len(packages) > MAX_PACKAGES:
        raise ValueError("dependency package count exceeds limit or is empty")
    packages = sorted(packages, key=lambda package: (package["name"], package["version"]))
    size = sum(notice.get("source_bytes", notice["bytes"])
               for package in packages for key in ("notices", "embedded_notices")
               for notice in package[key])
    if size > MAX_TOTAL_BYTES:
        raise ValueError("source notice corpus exceeds total byte limit")
    inventory = {
        "schema": "forge-runtime-license-materials/v1", "target": target,
        "cargo_lock_sha256": cargo_lock_sha256, "project_license": None,
        "distribution_clearance": "not_established",
        "scope": "Cargo selected CLI normal/build dependency declarations with default features; "
                 "includes build dependencies and proc macros; source notice candidate corpus",
        "not_a_binary_sbom": True, "notice_completeness": "not_established",
        "native_and_system_license_review": "not_established",
        "license_expression_choices": "not_made; declaration strings preserved verbatim",
        "system_libraries": "not copied; see binary dependency manifest separately",
        "source_integrity": "non-atomic local source observation and notice-byte hashes only; "
                            "registry archive/source integrity not attested",
        "source_material_bytes": size, "packages": _without_text(packages),
    }
    text = ("THIRD-PARTY SOURCE NOTICE MATERIALS\n\n"
            "This bundle preserves declared license strings and candidate source notices.\n"
            "It is not legal clearance, a complete notice determination, or a binary SBOM.\n"
            "The project license is unresolved. No OR-license choice has been made.\n"
            "The Cargo normal/build target graph includes build dependencies and proc macros.\n"
            "Matched package files may describe source that is not compiled into the binary.\n"
            "Native per-file notices, toolchain/runtime contributions and system-library licensing\n"
            "require separate review. Host system libraries are not included in this bundle.\n")
    for package in packages:
        text += (f"\nPACKAGE: {package['name']} {package['version']}\n"
                 f"DECLARED LICENSE (verbatim): {package['license_declared']!r}\n")
        for key in ("notices", "embedded_notices"):
            for notice in package[key]:
                text += _render_notice(package, notice, key == "embedded_notices")
    return inventory, text


def _capture(command, cwd):
    process = None
    try:
        process = subprocess.Popen(command, cwd=cwd, stdout=subprocess.PIPE,
                                   stderr=subprocess.DEVNULL)
        data = _capture_stdout(process)
    except (OSError, subprocess.SubprocessError):
        raise ValueError("offline Cargo dependency observation failed") from None
    finally:
        if process is not None:
            process.stdout.close()
            if process.poll() is None:
                process.kill()
            process.wait()
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        raise ValueError("Cargo dependency observation is not valid UTF-8") from None


def _capture_stdout(process):
    data = bytearray()
    deadline = time.monotonic() + 120
    with selectors.DefaultSelector() as selector:
        selector.register(process.stdout, selectors.EVENT_READ)
        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise ValueError("offline Cargo dependency observation timed out")
            if not selector.select(min(1, remaining)):
                continue
            block = os.read(process.stdout.fileno(), 65536)
            if not block:
                break
            if len(data) + len(block) > MAX_TOTAL_BYTES:
                raise ValueError("Cargo dependency observation exceeds byte limit")
            data.extend(block)
    remaining = deadline - time.monotonic()
    if remaining <= 0 or process.wait(timeout=remaining) != 0:
        raise ValueError("offline Cargo dependency observation failed")
    return data


def _observe(root, target):
    directory = root / "forge-runtime"
    metadata = _capture(["cargo", "metadata", "--format-version", "1", "--locked", "--offline",
                         "--filter-platform", target], directory)
    tree = _capture(["cargo", "tree", "-p", "forge-runtime-cli", "--target", target,
                     "--edges", "normal,build", "--prefix", "none", "--format", "{p}",
                     "--locked", "--offline"], directory)
    try:
        packages = select_packages(json.loads(metadata), tree)
    except (KeyError, TypeError, json.JSONDecodeError):
        raise ValueError("malformed Cargo dependency observation") from None
    for package in packages:
        if package.get("source") is None:
            try:
                Path(package["manifest_path"]).relative_to(directory)
            except ValueError:
                raise ValueError("local dependency is outside the Runtime workspace") from None
    return packages


def _write_outputs(package_dir, outputs):
    if any(os.path.lexists(package_dir / name) for name in outputs):
        raise ValueError("refusing to overwrite existing license material")
    created = []
    try:
        for name, data in outputs.items():
            with (package_dir / name).open("xb") as destination:
                created.append(package_dir / name)
                destination.write(data)
    except BaseException:
        for path in created:
            path.unlink()
        raise


def write_materials(package_dir, root, target):
    """Observe locked offline Cargo sources and add two flat package artifacts."""
    root, package_dir = Path(root), Path(package_dir)
    selected = _observe(root, target)
    budget = {"bytes": 0, "entries": 0}
    packages = [collect_package_materials(package, budget) for package in selected]
    lock_hash = _hash((root / "forge-runtime/Cargo.lock").read_bytes())
    inventory, notices = render_materials(packages, target, lock_hash)
    outputs = {INVENTORY_FILE: (json.dumps(inventory, ensure_ascii=False, sort_keys=True,
                                          indent=2) + "\n").encode("utf-8"),
               NOTICES_FILE: notices.encode("utf-8")}
    _write_outputs(package_dir, outputs)
    return {"inventory_file": INVENTORY_FILE, "notices_file": NOTICES_FILE,
            "inventory_sha256": _hash(outputs[INVENTORY_FILE]),
            "notices_sha256": _hash(outputs[NOTICES_FILE]),
            "package_count": len(packages),
            "registry_package_count": sum(package["source"] == REGISTRY for package in packages),
            "project_license": None, "distribution_clearance": "not_established"}
