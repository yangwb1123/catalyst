"""Exercise capture bounds and child cleanup without a provider or Runtime build."""

import errno
import os
from pathlib import Path
import signal
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

import forge_runtime_model_validation_process as process


class BoundedProcessTests(unittest.TestCase):
    def run_python(self, source, timeout=2, **limits):
        return process.run_process(
            [sys.executable, "-c", source], Path.cwd(), {}, timeout, **limits)

    def assert_failure(self, code, source, **options):
        with self.assertRaises(process.ProcessFailure) as raised:
            self.run_python(source, **options)
        self.assertEqual(raised.exception.code, code)

    def test_captures_both_pipes_and_nonzero_exit_without_printing(self):
        result = self.run_python(
            "import os; os.write(1,b'out'); os.write(2,b'err'); raise SystemExit(7)")
        self.assertEqual((result.stdout, result.stderr, result.returncode),
                         (b"out", b"err", 7))

    def test_stdout_flood_stops_at_configured_bound(self):
        self.assert_failure("process_stdout_limit",
                            "import os\nwhile True: os.write(1,b'x'*8192)",
                            stdout_limit=4096)

    def test_stderr_flood_stops_at_configured_bound(self):
        self.assert_failure("process_stderr_limit",
                            "import os\nwhile True: os.write(2,b'x'*8192)",
                            stderr_limit=4096)

    def test_simultaneous_pipes_do_not_deadlock(self):
        source = ("import os\nfor _ in range(32):\n"
                  " os.write(1,b'o'*4096)\n os.write(2,b'e'*4096)\n")
        result = self.run_python(source, stdout_limit=131072, stderr_limit=131072)
        self.assertEqual(result.returncode, 0)
        self.assertEqual(result.stdout, b"o" * 131072)
        self.assertEqual(result.stderr, b"e" * 131072)

    def test_timeout_stops_a_signal_ignoring_child_and_reaps_it(self):
        with tempfile.TemporaryDirectory() as directory:
            marker = Path(directory) / "pid"
            source = ignoring_child(marker)
            started = time.monotonic()
            self.assert_failure("process_timeout", source, timeout=0.2)
            self.assertLess(time.monotonic() - started, 8)
            self.assertTrue(marker.exists(), "the test child did not start")
            self.assert_stopped(int(marker.read_text()))

    def test_cancellation_cleans_up_before_returning_fixed_error(self):
        with tempfile.TemporaryDirectory() as directory:
            marker = Path(directory) / "pid"
            interrupted = threading.Event()
            timer = threading.Timer(0.3, interrupt_test, args=(interrupted,))
            timer.start()
            try:
                self.assert_failure("process_interrupted", ignoring_child(marker))
            finally:
                timer.cancel()
                timer.join()
            self.assertTrue(interrupted.is_set())
            self.assertTrue(marker.exists(), "the test child did not start")
            self.assert_stopped(int(marker.read_text()))

    def test_start_failure_does_not_expose_path_or_environment(self):
        sentinel = "private-endpoint-and-key-sentinel"
        with self.assertRaises(process.ProcessFailure) as raised:
            process.run_process(["/nonexistent/" + sentinel], Path.cwd(),
                                {"OPENAI_API_KEY": sentinel}, 1)
        self.assertEqual(raised.exception.code, "process_start_failed")
        self.assertNotIn(sentinel, str(raised.exception))

    @unittest.skipUnless(hasattr(os, "fork"), "requires Unix process groups")
    def test_timeout_stops_a_descendant_in_the_same_process_group(self):
        with tempfile.TemporaryDirectory() as directory:
            leader = Path(directory) / "leader"
            descendant = Path(directory) / "descendant"
            source = ("import os,signal,time\n"
                      "signal.signal(signal.SIGTERM,signal.SIG_IGN)\n"
                      "pid=os.fork()\n"
                      f"marker={str(leader)!r} if pid else {str(descendant)!r}\n"
                      "open(marker,'w').write(str(os.getpid()))\n"
                      "while True: time.sleep(1)\n")
            self.assert_failure("process_timeout", source, timeout=0.2)
            self.assert_stopped(int(leader.read_text()))
            self.assert_descendant_stopped(descendant.read_text())

    def test_timeout_applies_after_both_output_pipes_close(self):
        self.assert_failure("process_timeout",
                            "import os,time; os.close(1); os.close(2); time.sleep(30)",
                            timeout=0.2)

    @unittest.skipUnless(hasattr(os, "fork"), "requires Unix process groups")
    def test_successful_leader_exit_stops_descendant_with_closed_pipes(self):
        with tempfile.TemporaryDirectory() as directory:
            marker = Path(directory) / "descendant"
            source = ("import os,time\n"
                      "pid=os.fork()\n"
                      "if pid:\n"
                      f" open({str(marker)!r},'w').write(str(pid))\n"
                      "else:\n"
                      " os.close(1); os.close(2); time.sleep(30)\n")
            result = self.run_python(source)
            self.assertEqual(result.returncode, 0)
            self.assert_descendant_stopped(marker.read_text())

    def test_descendant_observation_accepts_reaping_during_procfs_read(self):
        with patch.object(Path, "read_text", side_effect=ProcessLookupError(errno.ESRCH, "process reaped")) as read:
            self.assert_descendant_stopped(123)
        read.assert_called_once_with()

    def test_descendant_observation_does_not_hide_procfs_access_errors(self):
        with patch.object(Path, "read_text", side_effect=PermissionError(errno.EACCES, "access denied")):
            with self.assertRaises(PermissionError):
                self.assert_descendant_stopped(123)

    def assert_stopped(self, pid):
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            return
        self.fail("child still exists after process runner returned")

    def assert_descendant_stopped(self, pid):
        state = Path("/proc") / str(pid) / "stat"
        deadline = time.monotonic() + 1
        while time.monotonic() < deadline:
            try:
                if state.read_text().split()[2] == "Z":
                    return
            except (FileNotFoundError, ProcessLookupError):
                # Linux can return ESRCH if the process is reaped after open.
                return
            time.sleep(0.01)
        self.fail("the process-group descendant is still running")


def ignoring_child(marker):
    return ("import os,signal,time\n"
            "signal.signal(signal.SIGINT,signal.SIG_IGN)\n"
            "signal.signal(signal.SIGTERM,signal.SIG_IGN)\n"
            f"open({str(marker)!r},'w').write(str(os.getpid()))\n"
            "while True: time.sleep(1)\n")


def interrupt_test(interrupted):
    interrupted.set()
    os.kill(os.getpid(), signal.SIGINT)


if __name__ == "__main__":
    unittest.main()
