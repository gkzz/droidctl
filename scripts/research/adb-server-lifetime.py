#!/usr/bin/env python3
"""Test private ADB server lifetime under a Linux child subreaper."""

import ctypes
import os
import select
import signal
import socket
import subprocess
import sys
import tempfile
import time

TIMEOUT = 5
PR_SET_CHILD_SUBREAPER = 36


def enable_subreaper():
    libc = ctypes.CDLL(None, use_errno=True)
    if libc.prctl(PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0) != 0:
        errno = ctypes.get_errno()
        raise OSError(errno, os.strerror(errno))


def serve_as_test_parent(path):
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(path)
        listener.listen()
        fd = listener.fileno()
        env = dict(
            os.environ,
            HOME=os.path.dirname(path),
            ANDROID_USER_HOME=os.path.dirname(path),
            ADB_MDNS_AUTO_CONNECT="",
            ADB_LOCAL_TRANSPORT_MAX_PORT="0",
        )
        child = subprocess.Popen(
            ["adb", "-L", f"acceptfd:{fd}", "server", "nodaemon"],
            pass_fds=(fd,),
            env=env,
            process_group=0,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        try:
            print(child.pid, flush=True)
            sys.stdin.buffer.read(1)
        finally:
            child.kill()
            child.wait()


def check_version(path):
    with socket.socket(socket.AF_UNIX) as conn:
        conn.settimeout(TIMEOUT)
        conn.connect(path)
        conn.sendall(b"000chost:version")
        with conn.makefile("rb") as response:
            if response.read(8) != b"OKAY0004":
                raise RuntimeError("Expected an ADB version response")
            version = response.read(4)
            if len(version) != 4:
                raise RuntimeError("Incomplete ADB version response")
            int(version, 16)


def stop_child(pid):
    try:
        os.kill(pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    deadline = time.monotonic() + TIMEOUT
    while time.monotonic() < deadline:
        if os.waitpid(pid, os.WNOHANG)[0] == pid:
            return
        time.sleep(0.05)
    os.kill(pid, signal.SIGKILL)
    os.waitpid(pid, 0)


def probe(directory):
    parents = []
    children = []
    orphan = None
    paths = [os.path.join(directory, name) for name in ("first.sock", "second.sock")]
    try:
        for path in paths:
            parent = subprocess.Popen(
                [sys.executable, __file__, "--test-parent", path],
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                text=True,
                start_new_session=True,
            )
            parents.append(parent)
            with parent.stdout as output:
                if not select.select([output], [], [], TIMEOUT)[0]:
                    raise TimeoutError("Test parent did not report its child PID")
                pid = output.readline().strip()
                if not pid:
                    raise RuntimeError("Test parent exited before reporting its child PID")
                children.append(int(pid))
            check_version(path)
        print("Two private servers answered host:version", flush=True)

        orphan = children[1]
        parents[1].kill()
        if parents[1].wait(timeout=TIMEOUT) != -signal.SIGKILL:
            raise RuntimeError("Second test parent did not exit from SIGKILL")
        check_version(paths[1])
        print("Second server still answered after its parent received SIGKILL", flush=True)

        stop_child(orphan)
        orphan = None
        check_version(paths[0])
        print("First server still answered after stopping the second server", flush=True)
    finally:
        for parent in parents:
            parent.stdin.close()
            if parent.poll() is None:
                parent.wait(timeout=TIMEOUT)
        if orphan is not None and parents[1].returncode == -signal.SIGKILL:
            stop_child(orphan)


def main():
    if sys.platform != "linux":
        raise SystemExit("This probe requires Linux")
    enable_subreaper()
    with tempfile.TemporaryDirectory(prefix="adb-orphan-", dir="/tmp") as directory:
        probe(directory)
    print("Owned ADB servers stopped and reaped")


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--test-parent":
        serve_as_test_parent(sys.argv[2])
    else:
        main()
