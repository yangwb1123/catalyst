"""Bounded subprocess capture for the explicit model-validation driver."""

from dataclasses import dataclass
import os
import selectors
import signal
import subprocess
import time

STDOUT_LIMIT = 4 * 1024 * 1024
STDERR_LIMIT = 64 * 1024


class ProcessFailure(Exception):
    """Only a fixed, content-free code may cross the process boundary."""

    def __init__(self, code):
        self.code = code
        super().__init__(code)


@dataclass(frozen=True)
class ProcessResult:
    stdout: bytes
    stderr: bytes
    returncode: int


def _signal_group(process, number):
    try:
        os.killpg(process.pid, number)
    except ProcessLookupError:
        pass
    except OSError:
        raise ProcessFailure("process_cleanup_failed") from None


def _stop(process):
    # Participating descendants in this process group only; not an OS sandbox.
    _signal_group(process, signal.SIGTERM)
    deadline = time.monotonic() + 1
    while time.monotonic() < deadline:
        observed = os.waitid(os.P_PID, process.pid,
                             os.WEXITED | os.WNOHANG | os.WNOWAIT)
        if observed is not None:
            break
        time.sleep(0.01)
    _signal_group(process, signal.SIGKILL)
    try:
        process.wait(timeout=2)
    except subprocess.TimeoutExpired:
        raise ProcessFailure("process_cleanup_failed") from None


def _finish(process, deadline):
    # Retain the exited leader until after group cleanup, avoiding PID reuse.
    while time.monotonic() < deadline:
        observed = os.waitid(os.P_PID, process.pid,
                             os.WEXITED | os.WNOHANG | os.WNOWAIT)
        if observed is not None:
            _signal_group(process, signal.SIGKILL)
            return process.wait(timeout=2)
        time.sleep(0.01)
    raise ProcessFailure("process_timeout")


def _capture(process, timeout, stdout_limit, stderr_limit):
    buffers = {"stdout": bytearray(), "stderr": bytearray()}
    limits = {"stdout": stdout_limit, "stderr": stderr_limit}
    deadline = time.monotonic() + timeout
    with selectors.DefaultSelector() as selector:
        for name in buffers:
            pipe = getattr(process, name)
            os.set_blocking(pipe.fileno(), False)
            selector.register(pipe, selectors.EVENT_READ, name)
        while selector.get_map():
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise ProcessFailure("process_timeout")
            for key, _ in selector.select(min(remaining, 0.1)):
                chunk = os.read(key.fd, 64 * 1024)
                if not chunk:
                    selector.unregister(key.fileobj)
                    continue
                name = key.data
                if len(buffers[name]) + len(chunk) > limits[name]:
                    raise ProcessFailure("process_" + name + "_limit")
                buffers[name].extend(chunk)
    returncode = _finish(process, deadline)
    return ProcessResult(bytes(buffers["stdout"]), bytes(buffers["stderr"]),
                         returncode)


def run_process(arguments, cwd, env, timeout, stdout_limit=STDOUT_LIMIT,
                stderr_limit=STDERR_LIMIT):
    """Run without shell, bound both pipes, and reap on every abnormal exit."""
    try:
        process = subprocess.Popen(arguments, cwd=cwd, env=env,
                                   stdin=subprocess.DEVNULL,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                   start_new_session=True)
    except (OSError, ValueError):
        raise ProcessFailure("process_start_failed") from None
    try:
        return _capture(process, timeout, stdout_limit, stderr_limit)
    except KeyboardInterrupt:
        _stop(process)
        raise ProcessFailure("process_interrupted") from None
    except ProcessFailure:
        _stop(process)
        raise
    except Exception:
        _stop(process)
        raise ProcessFailure("process_io_failed") from None
    finally:
        process.stdout.close()
        process.stderr.close()
