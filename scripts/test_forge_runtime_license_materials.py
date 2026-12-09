"""Offline fixture tests for the preview's declared third-party materials."""
import copy
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

import forge_runtime_license_materials as materials


REGISTRY = "registry+https://github.com/rust-lang/crates.io-index"


def sha256(value):
    return hashlib.sha256(value).hexdigest()


class LicenseFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        runtime = self.root / "forge-runtime"
        runtime.mkdir()
        (runtime / "Cargo.lock").write_bytes(b"# synthetic locked dependency fixture\n")
        self.staged = self.root / "package"
        self.staged.mkdir()
        self.cli = self.package("forge-runtime-cli", "0.1.0", source=None)
        self.cli["license"] = None
        self.alpha = self.package("alpha", "1.2.3")
        self.builder = self.package("builder", "2.0.0")
        self.dev = self.package("dev-only", "9.9.9", notice=None)
        self.metadata = {"packages": [self.dev, self.builder, self.cli, self.alpha]}
        self.tree = "\n".join([
            f"forge-runtime-cli v0.1.0 ({self.source(self.cli)})", "alpha v1.2.3",
            "builder v2.0.0 (proc-macro)", "alpha v1.2.3 (*)", "",
        ])

    def package(self, name, version, source=REGISTRY, notice=b"Fixture license.\n"):
        parent = self.root / ("sources" if source is not None else "forge-runtime/crates")
        folder = parent / f"{name}-{version}"
        folder.mkdir(parents=True)
        manifest = folder / "Cargo.toml"
        manifest.write_text(f'[package]\nname = "{name}"\nversion = "{version}"\n')
        if notice is not None and source is not None:
            (folder / "LICENSE").write_bytes(notice)
        return {"name": name, "version": version, "source": source,
                "manifest_path": str(manifest), "license": "MIT OR Apache-2.0",
                "license_file": None, "id": f"{source}#{name}@{version}"}

    @staticmethod
    def source(package):
        return Path(package["manifest_path"]).parent

    def capture(self, command, _cwd=None, **_kwargs):
        if "metadata" in command:
            return json.dumps(self.metadata)
        if "tree" in command:
            return self.tree
        raise AssertionError(f"unexpected external command: {command}")

    def write(self):
        with patch.object(materials, "_capture", side_effect=self.capture):
            return materials.write_materials(self.staged, self.root, "fixture-target")

    def assert_unpublished(self):
        self.assertEqual(list(self.staged.iterdir()), [])


class SelectionTests(LicenseFixture):
    def test_tree_selects_exact_normal_and_build_packages_without_dev_extras(self):
        selected = materials.select_packages(self.metadata, self.tree)
        self.assertEqual({(item["name"], item["version"]) for item in selected}, {
            ("forge-runtime-cli", "0.1.0"), ("alpha", "1.2.3"), ("builder", "2.0.0"),
        })
        # The dev package has no license file, so accidentally collecting it fails.
        self.write()
        inventory = (self.staged / "license-inventory.json").read_text()
        self.assertNotIn("dev-only", inventory)

    def test_ambiguous_package_identity_fails_closed(self):
        duplicate = copy.deepcopy(self.alpha)
        duplicate["source"] = "registry+https://example.invalid/other-index"
        self.metadata["packages"].append(duplicate)
        with self.assertRaises(ValueError):
            materials.select_packages(self.metadata, self.tree)

    def test_unknown_tree_package_and_unsupported_source_fail_closed(self):
        with self.assertRaises(ValueError):
            materials.select_packages(self.metadata, self.tree + "unknown v1.0.0\n")
        self.alpha["source"] = "git+https://example.invalid/alpha#123"
        with self.assertRaises(ValueError):
            materials.select_packages(self.metadata, self.tree)

    def test_malformed_tree_line_is_not_silently_dropped(self):
        with self.assertRaises(ValueError):
            materials.select_packages(self.metadata, self.tree + "alpha v1.2.3 unexpected\n")

    def test_local_tree_location_cannot_substitute_another_source_directory(self):
        original = str(self.source(self.cli))
        tree = self.tree.replace(original, str(self.root / "substituted"))
        with self.assertRaises(ValueError):
            materials.select_packages(self.metadata, tree)

    def test_cargo_observation_pins_offline_target_graph_and_working_directory(self):
        with patch.object(materials, "_capture", side_effect=self.capture) as capture:
            materials.write_materials(self.staged, self.root, "fixture-target")
        commands = {call.args[0][1]: call for call in capture.call_args_list}
        self.assertEqual(set(commands), {"metadata", "tree"})
        for call in commands.values():
            self.assertEqual(call.args[1], self.root / "forge-runtime")
            self.assertIn("--locked", call.args[0])
            self.assertIn("--offline", call.args[0])
        metadata, tree = commands["metadata"].args[0], commands["tree"].args[0]
        self.assertEqual(metadata[metadata.index("--filter-platform") + 1], "fixture-target")
        self.assertEqual(tree[tree.index("--target") + 1], "fixture-target")
        self.assertEqual(tree[tree.index("-p") + 1], "forge-runtime-cli")
        self.assertEqual(tree[tree.index("--edges") + 1], "normal,build")
        self.assertEqual(tree[tree.index("--prefix") + 1], "none")
        self.assertEqual(tree[tree.index("--format") + 1], "{p}")


class CollectionTests(LicenseFixture):
    def test_expression_and_raw_utf8_notice_are_preserved(self):
        raw = "Copyright © fixture\r\nPermission follows.\r\n".encode("utf-8")
        self.alpha["license"] = "(MIT OR Apache-2.0) AND BSD-3-Clause"
        (self.source(self.alpha) / "LICENSE").write_bytes(raw)
        collected = materials.collect_package_materials(self.alpha)
        self.assertEqual(collected["license_declared"], self.alpha["license"])
        notice = next(item for item in collected["notices"] if item["path"] == "LICENSE")
        self.assertEqual(notice["text"].encode("utf-8"), raw)
        self.assertEqual(notice["bytes"], len(raw))
        self.assertEqual(notice["sha256"], sha256(raw))
        _inventory, text = materials.render_materials([collected], "fixture-target", "a" * 64)
        self.assertIn(raw.decode("utf-8"), text)

    def test_recursive_notices_and_explicit_nonstandard_license_file_are_collected(self):
        root = self.source(self.alpha)
        nested = root / "vendor/deeper"
        nested.mkdir(parents=True)
        (nested / "COPYING.txt").write_bytes(b"Nested copying terms.\n")
        (nested / "NOTICE").write_bytes(b"Nested attribution.\n")
        (root / "custom-terms.blob").write_bytes(b"Declared custom terms.\n")
        self.alpha["license_file"] = "custom-terms.blob"
        result = materials.collect_package_materials(self.alpha)
        paths = {item["path"] for item in result["notices"]}
        self.assertEqual(paths, {"LICENSE", "vendor/deeper/COPYING.txt",
                                 "vendor/deeper/NOTICE", "custom-terms.blob"})
        self.assertEqual(result["license_file_declared"], "custom-terms.blob")

    def test_missing_registry_notice_and_invalid_utf8_are_rejected(self):
        with self.assertRaises(ValueError):
            materials.collect_package_materials(self.dev)
        (self.source(self.alpha) / "LICENSE").write_bytes(b"invalid utf-8: \xff")
        with self.assertRaises(ValueError):
            materials.collect_package_materials(self.alpha)

    def test_symlink_notice_and_unrelated_symlink_are_rejected(self):
        root = self.source(self.alpha)
        notice = root / "LICENSE"
        notice.unlink()
        outside = self.root / "outside-license"
        outside.write_bytes(b"Outside.\n")
        notice.symlink_to(outside)
        with self.assertRaises(ValueError):
            materials.collect_package_materials(self.alpha)
        notice.unlink()
        notice.write_bytes(b"Inside.\n")
        (root / "unrelated-link").symlink_to(self.root / "missing")
        with self.assertRaises(ValueError):
            materials.collect_package_materials(self.alpha)

    def test_declared_license_file_cannot_escape_package(self):
        outside = self.root / "outside-license"
        outside.write_bytes(b"Outside.\n")
        for path in ["../outside-license", str(outside)]:
            with self.subTest(path=path):
                self.alpha["license_file"] = path
                with self.assertRaises(ValueError):
                    materials.collect_package_materials(self.alpha)

    def test_manifest_symlink_cannot_redirect_package_scan(self):
        outside = self.root / "outside.toml"
        outside.write_bytes(b"[package]\n")
        for package in [self.alpha, self.cli]:
            with self.subTest(source=package["source"]):
                manifest = Path(package["manifest_path"])
                manifest.unlink()
                manifest.symlink_to(outside)
                with self.assertRaises(ValueError):
                    materials.collect_package_materials(package)

    def test_local_declared_license_cannot_traverse_symlink_ancestor(self):
        outside = self.root / "outside-legal"
        outside.mkdir()
        (outside / "terms.txt").write_bytes(b"Outside terms.\n")
        (self.source(self.cli) / "legal").symlink_to(outside, target_is_directory=True)
        self.cli["license_file"] = "legal/terms.txt"
        with self.assertRaises((ValueError, OSError)):
            materials.collect_package_materials(self.cli)

    def test_sqlite_excerpt_binds_exact_source_bytes_and_exclusive_byte_range(self):
        sqlite = self.package("libsqlite3-sys", "0.30.1")
        folder = self.source(sqlite) / "sqlite3"
        folder.mkdir()
        excerpt = b"/*\r\n** SQLite public-domain dedication.\r\n*/"
        source = excerpt + b"\r\n#define SQLITE_VERSION \"fixture\"\r\n"
        (folder / "sqlite3.h").write_bytes(source)
        collected = materials.collect_package_materials(sqlite)
        embedded = collected["embedded_notices"]
        self.assertEqual(len(embedded), 1)
        notice = embedded[0]
        self.assertEqual(notice["path"], "sqlite3/sqlite3.h")
        self.assertEqual(notice["source_bytes"], len(source))
        self.assertEqual(notice["source_sha256"], sha256(source))
        self.assertEqual((notice["byte_start"], notice["byte_end"]), (0, len(excerpt)))
        self.assertEqual(notice["text"].encode("utf-8"), excerpt)
        self.assertEqual(notice["bytes"], len(excerpt))
        self.assertEqual(notice["sha256"], sha256(excerpt))
        inventory, rendered = materials.render_materials([collected], "fixture-target", "a" * 64)
        self.assertNotIn('"text"', json.dumps(inventory))
        self.assertIn(excerpt.decode("utf-8"), rendered)

    def test_sqlite_missing_header_does_not_claim_complete_native_review(self):
        sqlite = self.package("libsqlite3-sys", "0.30.1")
        collected = materials.collect_package_materials(sqlite)
        self.assertEqual(collected["embedded_notices"], [])
        self.assertTrue(collected["native_review_gaps"])


class PublicationTests(LicenseFixture):
    def test_success_produces_two_deterministic_files_without_absolute_paths(self):
        first_summary = self.write()
        first = {path.name: path.read_bytes() for path in self.staged.iterdir()}
        self.assertEqual(set(first), {"license-inventory.json", "THIRD_PARTY_NOTICES.txt"})
        self.assertEqual(first_summary["inventory_sha256"], sha256(first["license-inventory.json"]))
        self.assertEqual(first_summary["notices_sha256"], sha256(first["THIRD_PARTY_NOTICES.txt"]))
        self.assertEqual(first_summary["inventory_file"], "license-inventory.json")
        self.assertEqual(first_summary["notices_file"], "THIRD_PARTY_NOTICES.txt")
        self.assertEqual(first_summary["package_count"], 3)
        self.assertEqual(first_summary["registry_package_count"], 2)
        self.assertIsNone(first_summary["project_license"])
        self.assertEqual(first_summary["distribution_clearance"], "not_established")
        inventory = json.loads(first["license-inventory.json"])
        self.assertEqual(inventory["cargo_lock_sha256"], sha256(
            (self.root / "forge-runtime/Cargo.lock").read_bytes()))
        for content in first.values():
            self.assertNotIn(str(self.root).encode(), content)
        for path in self.staged.iterdir():
            path.unlink()
        self.metadata["packages"].reverse()
        self.tree = "\n".join(reversed(self.tree.splitlines())) + "\n"
        second_summary = self.write()
        second = {path.name: path.read_bytes() for path in self.staged.iterdir()}
        self.assertEqual(first, second)
        self.assertEqual(first_summary, second_summary)

    def test_missing_notice_failure_does_not_publish_partial_materials(self):
        (self.source(self.builder) / "LICENSE").unlink()
        with self.assertRaises(ValueError):
            self.write()
        self.assert_unpublished()

    def test_existing_output_and_dangling_symlink_are_preserved(self):
        existing = self.staged / "THIRD_PARTY_NOTICES.txt"
        existing.write_bytes(b"existing materials")
        with self.assertRaises(ValueError):
            self.write()
        self.assertEqual(existing.read_bytes(), b"existing materials")
        self.assertEqual(list(self.staged.iterdir()), [existing])
        existing.unlink()
        existing.symlink_to(self.root / "missing")
        with self.assertRaises(ValueError):
            self.write()
        self.assertTrue(existing.is_symlink())
        self.assertEqual(list(self.staged.iterdir()), [existing])

    def test_late_output_collision_removes_only_files_created_by_this_attempt(self):
        original_open = Path.open
        notices = self.staged / "THIRD_PARTY_NOTICES.txt"
        def competing_open(path, mode="r", *args, **kwargs):
            if path == notices and mode == "xb":
                with original_open(path, "wb") as stream:
                    stream.write(b"concurrent materials")
            return original_open(path, mode, *args, **kwargs)
        with patch.object(Path, "open", competing_open):
            with self.assertRaises(FileExistsError):
                self.write()
        self.assertEqual(notices.read_bytes(), b"concurrent materials")
        self.assertEqual(list(self.staged.iterdir()), [notices])

    def test_file_and_scan_caps_reject_before_publishing(self):
        for constant, limit in [("MAX_FILE_BYTES", 4), ("MAX_SCAN_ENTRIES", 1)]:
            with self.subTest(cap=constant):
                with patch.object(materials, constant, limit):
                    with self.assertRaises(ValueError):
                        self.write()
                self.assert_unpublished()

    def test_aggregate_and_package_caps_reject_before_publishing(self):
        for package in [self.alpha, self.builder]:
            (self.source(package) / "LICENSE").write_bytes(b"x" * 8192)
        for constant, limit in [("MAX_TOTAL_BYTES", 12288), ("MAX_PACKAGES", 1)]:
            with self.subTest(cap=constant):
                with patch.object(materials, constant, limit):
                    with self.assertRaises(ValueError):
                        self.write()
                self.assert_unpublished()

    def test_shared_remaining_byte_budget_rejects_before_later_invalid_utf8_read(self):
        (self.source(self.alpha) / "LICENSE").write_bytes(b"a" * 8)
        (self.source(self.builder) / "LICENSE").write_bytes(b"\xff" * 8)
        with patch.object(materials, "MAX_TOTAL_BYTES", 12):
            with self.assertRaisesRegex(ValueError, "total byte limit"):
                self.write()
        self.assert_unpublished()

    def test_scan_entry_budget_is_shared_across_selected_packages(self):
        # Each registry fixture has two entries; each is below the cap on its own.
        with patch.object(materials, "MAX_SCAN_ENTRIES", 3):
            with self.assertRaisesRegex(ValueError, "scan exceeds entry limit"):
                self.write()
        self.assert_unpublished()

    def test_scan_stops_consuming_directory_entries_when_budget_is_exhausted(self):
        root = self.source(self.alpha)
        for index in range(32):
            (root / f"other-{index}").write_bytes(b"ordinary source")
        original_scandir, seen = materials.os.scandir, []
        class BoundedScan:
            def __init__(self, path):
                self.entries = original_scandir(path)

            def __enter__(self):
                return self

            def __exit__(self, *_args):
                self.entries.close()

            def __iter__(self):
                return self

            def __next__(self):
                entry = next(self.entries)
                seen.append(entry.name)
                if len(seen) > 2:
                    raise AssertionError("source scan eagerly consumed entries beyond its budget")
                return entry
        with patch.object(materials.os, "scandir", BoundedScan):
            with patch.object(materials, "MAX_SCAN_ENTRIES", 1):
                with self.assertRaisesRegex(ValueError, "scan exceeds entry limit"):
                    self.write()
        self.assertEqual(len(seen), 2)
        self.assert_unpublished()


class CaptureTests(LicenseFixture):
    def test_bounded_capture_decodes_exact_stdout_and_discards_stderr(self):
        script = "import sys; sys.stderr.write('stderr is separate'); " \
                 "sys.stdout.buffer.write('captured ©\\r\\n'.encode('utf-8'))"
        result = materials._capture([sys.executable, "-c", script], self.root)
        self.assertEqual(result, "captured ©\r\n")
        self.assert_unpublished()

    def test_oversized_capture_kills_and_reaps_process_without_storing_stderr(self):
        script = "import os,time; os.write(2,b'private-stderr'*8192); " \
                 "os.write(1,b'x'*4096); time.sleep(5)"
        original_popen = materials.subprocess.Popen
        children, options = [], []
        def start_child(command, **kwargs):
            options.append(kwargs)
            child = original_popen(command, **kwargs)
            children.append(child)
            return child
        started = time.monotonic()
        with patch.object(materials.subprocess, "Popen", side_effect=start_child):
            with patch.object(materials, "MAX_TOTAL_BYTES", 1024):
                with self.assertRaises(ValueError) as error:
                    materials._capture([sys.executable, "-c", script], self.root)
        self.assertEqual(str(error.exception), "Cargo dependency observation exceeds byte limit")
        self.assertLess(time.monotonic() - started, 3)
        self.assertEqual(options[0]["stderr"], materials.subprocess.DEVNULL)
        self.assertIsNotNone(children[0].poll())
        self.assert_unpublished()


if __name__ == "__main__":
    unittest.main()
