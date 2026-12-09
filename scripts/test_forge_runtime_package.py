"""Regression tests for preview provenance, checksums, and artifact preservation."""
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import package_forge_runtime as package


class PackageTests(unittest.TestCase):
    def test_cargo_metadata_uses_the_directory_with_the_pinned_toolchain(self):
        metadata = '{"packages":[{"name":"forge-runtime-cli","version":"1.2.3"}]}'
        with patch.object(package, "capture", return_value=metadata) as capture:
            self.assertEqual(package.crate_version(), "1.2.3")
        self.assertEqual(capture.call_args.args[1], package.ROOT / "forge-runtime")

    def test_release_build_uses_the_directory_with_the_pinned_toolchain(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            staged = root / "package"
            staged.mkdir()
            target = root / "target"
            source = target / package.TARGET / "release/forge-runtime"
            source.parent.mkdir(parents=True)
            source.write_bytes(b"test binary")
            with patch.object(package.subprocess, "run") as run:
                package.build(staged, target)
            self.assertEqual(run.call_args_list[0].kwargs["cwd"], package.ROOT / "forge-runtime")

    def test_dependency_floor_uses_numeric_versions(self):
        result = package.dependency_metadata(
            "Shared library: [libc.so.6]", "GLIBC_2.9 GLIBC_2.39 GLIBC_2.3.4", "libc.so.6 => /lib/libc.so.6")
        self.assertEqual(result["minimum_required_glibc_symbol_version"], "2.39")
        self.assertEqual(result["direct_shared_libraries"], ["libc.so.6"])

    def test_unresolved_or_non_glibc_binary_is_rejected(self):
        with self.assertRaisesRegex(ValueError, "unresolved"):
            package.dependency_metadata("", "GLIBC_2.39", "libdbus-1.so.3 => not found")
        with self.assertRaisesRegex(ValueError, "GNU/Linux"):
            package.dependency_metadata("", "", "statically linked")

    def test_preexisting_files_and_dangling_symlinks_are_preserved(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            archive = root / "preview.tar.gz"
            archive.write_bytes(b"existing release")
            with self.assertRaisesRegex(ValueError, "overwrite"):
                package.destinations(root, "preview")
            self.assertEqual(archive.read_bytes(), b"existing release")
            archive.unlink()
            archive.symlink_to(root / "missing")
            with self.assertRaisesRegex(ValueError, "overwrite"):
                package.destinations(root, "preview")
            self.assertTrue(archive.is_symlink())

    def test_source_fingerprint_detects_untracked_content_changes(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self.git(root, "init", "-q")
            source = root / "forge-runtime"
            source.mkdir()
            (source / "Cargo.toml").write_text("[workspace]\n")
            self.git(root, "add", ".")
            self.git(root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
                     "commit", "-qm", "fixture")
            clean = package.source_snapshot(root)
            extra = source / "new.rs"
            extra.write_text("first")
            first = package.source_snapshot(root)
            extra.write_text("second")
            second = package.source_snapshot(root)
            self.assertEqual(first["commit"], clean["commit"])
            self.assertNotEqual(clean["source_fingerprint_sha256"], first["source_fingerprint_sha256"])
            self.assertNotEqual(first["source_fingerprint_sha256"], second["source_fingerprint_sha256"])
            self.assertTrue(second["source_changes"])

    def test_release_evidence_helper_is_source_bound_and_packaged_verbatim(self):
        helper = "scripts/forge_runtime_release_evidence.py"
        self.assertIn(helper, package.SOURCE_PATHS)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            staged = root / "preview"
            staged.mkdir()
            binary = staged / "forge-runtime"
            binary.write_bytes(b"binary fixture")

            invocation = {}

            def successful_smoke(command, **kwargs):
                invocation.update(command=command, kwargs=kwargs)
                (staged / "smoke-report.json").write_text(json.dumps({
                    "status": "passed", "binary_sha256": package.digest(binary)}))

            with patch.object(package.subprocess, "run", side_effect=successful_smoke):
                package.run_smoke(binary, staged)
            self.assertEqual((staged / "smoke.py").read_bytes(),
                             (package.ROOT / "scripts/forge_runtime_release_smoke.py").read_bytes())
            self.assertEqual((staged / Path(helper).name).read_bytes(),
                             (package.ROOT / helper).read_bytes())
            self.assertEqual(invocation["command"][:2], [package.sys.executable, "-B"])
            self.assertEqual(invocation["kwargs"]["env"]["PYTHONDONTWRITEBYTECODE"], "1")
            self.assertFalse((staged / "__pycache__").exists())
            checksums = package.write_checksums(staged)
            self.assertIn(Path(helper).name, checksums)
            archive = root / "preview.tar.gz"
            package.archive_package(staged, archive, checksums)
            with tarfile.open(archive, "r:gz") as source:
                self.assertIn(f"preview/{Path(helper).name}", source.getnames())

    def test_release_evidence_helper_bytes_change_the_source_fingerprint(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self.git(root, "init", "-q")
            helper = root / "scripts/forge_runtime_release_evidence.py"
            helper.parent.mkdir()
            helper.write_text("first\n")
            self.git(root, "add", ".")
            self.git(root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
                     "commit", "-qm", "fixture")
            first = package.source_snapshot(root)
            helper.write_text("second\n")
            second = package.source_snapshot(root)
            self.assertNotEqual(first["source_fingerprint_sha256"],
                                second["source_fingerprint_sha256"])
            self.assertIn(f"M {helper.relative_to(root)}", second["source_changes"])

    def test_smoke_helper_import_never_creates_bytecode_in_flat_package(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            scripts = root / "source/scripts"
            scripts.mkdir(parents=True)
            (scripts / "forge_runtime_release_evidence.py").write_text("VALUE = 1\n")
            (scripts / "forge_runtime_release_smoke.py").write_text(
                "import hashlib, json, sys\n"
                "import forge_runtime_release_evidence\n"
                "from pathlib import Path\n"
                "binary = Path(sys.argv[1])\n"
                "report = {'status': 'passed', "
                "'binary_sha256': hashlib.sha256(binary.read_bytes()).hexdigest()}\n"
                "Path(sys.argv[2]).write_text(json.dumps(report))\n")
            staged = root / "preview"
            staged.mkdir()
            binary = staged / "forge-runtime"
            binary.write_bytes(b"binary fixture")
            with patch.object(package, "ROOT", root / "source"), \
                    patch.dict(package.os.environ, {}, clear=True):
                package.run_smoke(binary, staged)
            self.assertEqual(list(staged.rglob("__pycache__")), [])
            self.assertEqual(list(staged.rglob("*.pyc")), [])
            archive = root / "preview.tar.gz"
            package.archive_package(staged, archive, package.write_checksums(staged))
            self.assertTrue(archive.is_file())

    def test_archive_checks_binary_bytes_and_checksum_document(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            staged = root / "preview"
            staged.mkdir()
            (staged / "forge-runtime").write_bytes(b"binary fixture")
            (staged / "license-inventory.json").write_bytes(b'{"scope":"fixture"}\n')
            (staged / "THIRD_PARTY_NOTICES.txt").write_bytes(b"unchanged source notice\n")
            checksums = package.write_checksums(staged)
            archive = root / "preview.tar.gz"
            package.archive_package(staged, archive, checksums)
            for name, content in [("forge-runtime", b"tampered"),
                                  ("THIRD_PARTY_NOTICES.txt", b"changed notice"),
                                  ("license-inventory.json", b"changed inventory"),
                                  ("SHA256SUMS", b"forged")]:
                self.corrupt_archive(archive, staged, name, content)
                with self.assertRaisesRegex(ValueError, "checksum|SHA256SUMS"):
                    package.verify_archive(archive, staged.name, checksums)

    def test_license_collection_failure_never_publishes_partial_package(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            source = {"source_fingerprint_sha256": "a" * 64}
            with patch.object(package, "prerequisites"), \
                    patch.object(package, "source_snapshot", return_value=source), \
                    patch.object(package, "crate_version", return_value="1.2.3"), \
                    patch.object(package, "build", side_effect=self.build_fixture), \
                    patch.object(package, "verify_version"), \
                    patch.object(package, "inspect_binary", return_value={}), \
                    patch.object(package, "run_smoke"), \
                    patch.object(package, "write_materials", side_effect=ValueError("unsafe notice")), \
                    patch.object(package, "publish_locally") as publish:
                with self.assertRaisesRegex(ValueError, "unsafe notice"):
                    package.package_preview(output)
            publish.assert_not_called()
            self.assertEqual(list(output.iterdir()), [])

    def test_packaged_model_verifier_prepares_outside_checkout_without_runtime_execution(self):
        with tempfile.TemporaryDirectory() as directory:
            staged = Path(directory)
            binary = staged / "forge-runtime"
            binary.write_bytes(b"non-executable preparation fixture")
            summary = package.model_validation_tool(staged, binary)
            self.assertEqual(summary["default_status"], "not_executed")
            self.assertTrue(summary["requires_explicit_cost_acknowledgment"])
            self.assertEqual(set(path.name for path in staged.iterdir()),
                             {binary.name, *package.MODEL_VALIDATION_FILES})
            for name in package.MODEL_VALIDATION_FILES:
                self.assertEqual((staged / name).read_bytes(),
                                 (package.ROOT / "scripts" / name).read_bytes())

    def test_model_verifier_failure_never_publishes_partial_package(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            with patch.object(package, "prerequisites"), \
                    patch.object(package, "source_snapshot", return_value={
                        "source_fingerprint_sha256": "b" * 64}), \
                    patch.object(package, "crate_version", return_value="1.2.3"), \
                    patch.object(package, "build", side_effect=self.build_fixture), \
                    patch.object(package, "verify_version"), \
                    patch.object(package, "inspect_binary", return_value={}), \
                    patch.object(package, "run_smoke"), \
                    patch.object(package, "write_materials", return_value={}), \
                    patch.object(package, "model_validation_tool", side_effect=ValueError("bad plan")), \
                    patch.object(package, "publish_locally") as publish:
                with self.assertRaisesRegex(ValueError, "bad plan"):
                    package.package_preview(output)
            publish.assert_not_called()
            self.assertEqual(list(output.iterdir()), [])

    def test_model_verifier_rejects_a_plan_claiming_execution(self):
        with tempfile.TemporaryDirectory() as directory:
            staged = Path(directory)
            binary = self.build_fixture(staged, None)
            def contradictory_plan(command, **_kwargs):
                report = Path(command[4])
                report.write_text(json.dumps({"status": "not_executed",
                    "binary_sha256": package.digest(binary), "execution_requested": True}))
            with patch.object(package.subprocess, "run", side_effect=contradictory_plan):
                with self.assertRaisesRegex(ValueError, "did not prepare"):
                    package.model_validation_tool(staged, binary)

    @staticmethod
    def build_fixture(staged, _target):
        binary = staged / "forge-runtime"
        binary.write_bytes(b"fixture")
        return binary

    def test_publication_failure_removes_only_new_artifacts(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            staging = root / "staging"
            staging.mkdir()
            folder = staging / "preview"
            folder.mkdir()
            (folder / "forge-runtime").write_bytes(b"binary")
            archive = staging / "preview.tar.gz"
            archive.write_bytes(b"new archive")
            original_link = os.link
            def failing_link(source, destination):
                if destination.parent.name == "preview":
                    raise OSError("failed file link")
                return original_link(source, destination)
            with patch.object(package.os, "link", side_effect=failing_link):
                with self.assertRaisesRegex(OSError, "failed file link"):
                    package.publish_locally(folder, archive, "0" * 64, root)
            self.assertFalse((root / "preview.tar.gz").exists())
            self.assertFalse((root / "preview.tar.gz.sha256").exists())
            self.assertFalse((root / "preview").exists())
            self.assertTrue(folder.is_dir())

    def test_concurrent_directory_creation_is_not_replaced(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            staging = root / "staging"
            staging.mkdir()
            folder = staging / "preview"
            folder.mkdir()
            archive = staging / "preview.tar.gz"
            archive.write_bytes(b"new archive")
            paths = package.destinations(root, "preview")
            paths[0].mkdir()
            original_inode = paths[0].stat().st_ino
            with patch.object(package, "destinations", return_value=paths):
                with self.assertRaises(FileExistsError):
                    package.publish_locally(folder, archive, "0" * 64, root)
            self.assertEqual(paths[0].stat().st_ino, original_inode)
            self.assertFalse(paths[1].exists())
            self.assertFalse(paths[2].exists())

    @staticmethod
    def git(root, *args):
        subprocess.run(["git", *args], cwd=root, check=True, capture_output=True)

    @staticmethod
    def corrupt_archive(archive, staged, name, content):
        with tarfile.open(archive, "w:gz") as output:
            for path in sorted(staged.iterdir()):
                data = content if path.name == name else path.read_bytes()
                info = tarfile.TarInfo(f"{staged.name}/{path.name}")
                info.size = len(data)
                output.addfile(info, io.BytesIO(data))


if __name__ == "__main__":
    unittest.main()
