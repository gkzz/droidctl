#!/usr/bin/env python3
"""Probe one private ADB server and a synthetic loopback TCP peer."""

import os
import re
import socket
import struct
import subprocess
import tempfile
import time
from contextlib import closing

PACKET = struct.Struct("<6I")
TIMEOUT = 8
SERVICE = "shell:echo droidctl-probe"
BANNER = b"device::ro.product.name=synthetic;ro.product.device=synthetic;"


class RequestRejected(RuntimeError):
    """The smart socket returned FAIL."""


def read_exact(conn, size):
    data = bytearray()
    while len(data) < size:
        block = conn.recv(size - len(data))
        if not block:
            raise EOFError("ADB connection closed")
        data.extend(block)
    return bytes(data)


def read_frame(conn):
    return read_exact(conn, int(read_exact(conn, 4), 16))


def send_request(conn, service):
    payload = service.encode("ascii")
    conn.sendall(f"{len(payload):04x}".encode("ascii") + payload)


def expect_okay(conn):
    status = read_exact(conn, 4)
    if status == b"FAIL":
        raise RequestRejected(read_frame(conn).decode("ascii", errors="replace"))
    if status != b"OKAY":
        raise RuntimeError(f"Unexpected ADB status: {status!r}")


def request(conn, service):
    send_request(conn, service)
    expect_okay(conn)


def read_packet(conn):
    command, local_id, _, size, _, _ = PACKET.unpack(read_exact(conn, PACKET.size))
    if size > 4096:
        raise RuntimeError(f"Unexpected synthetic packet size: {size}")
    return command.to_bytes(4, "little"), local_id, read_exact(conn, size)


def send_packet(conn, name, local_id, remote_id, payload=b""):
    command = int.from_bytes(name, "little")
    header = PACKET.pack(
        command, local_id, remote_id, len(payload), sum(payload), command ^ 0xFFFFFFFF
    )
    conn.sendall(header + payload)


def accept_peer(listener):
    conn, _ = listener.accept()
    conn.settimeout(TIMEOUT)
    return conn


def greet_peer(peer):
    command, _, _ = read_packet(peer)
    if command != b"CNXN":
        raise RuntimeError(f"Expected a peer CNXN, got {command!r}")
    send_packet(peer, b"CNXN", 0x01000001, 4096, BANNER)


def smart_socket(path):
    conn = socket.socket(socket.AF_UNIX)
    conn.settimeout(TIMEOUT)
    try:
        conn.connect(path)
    except OSError:
        conn.close()
        raise
    return conn


def query(path, service):
    with smart_socket(path) as conn:
        request(conn, service)
        return read_frame(conn)


def online_id(path, address):
    deadline = time.monotonic() + TIMEOUT
    while time.monotonic() < deadline:
        rows = query(path, "host:devices-l").splitlines()
        for row in rows:
            fields = row.split()
            if len(fields) < 2 or fields[0] != address.encode("ascii"):
                raise RuntimeError("Unexpected transport on the private server")
            match = re.search(rb"(?:^| )transport_id:([0-9]+)(?: |$)", row)
            if fields[1] == b"device" and match:
                return int(match[1])
        time.sleep(0.05)
    raise RuntimeError("Synthetic transport did not come online")


def probe(path, tcp, address):
    print(f"ADB server protocol: {query(path, 'host:version').decode('ascii')}")
    if query(path, "host:devices-l").strip():
        raise RuntimeError("Expected an empty private server before the probe")
    with smart_socket(path) as connect:
        request(connect, f"host:connect:{address}")
        # The connect reply body arrives after the peer handshake.
        with closing(accept_peer(tcp)) as first:
            greet_peer(first)
            if not read_frame(connect).startswith(b"connected"):
                raise RuntimeError("ADB did not connect to the synthetic peer")
            before = online_id(path, address)
            with smart_socket(path) as tracker, smart_socket(path) as pinned:
                request(tracker, "host:track-devices-l")
                if not re.search(rb"\sdevice\s", read_frame(tracker)):
                    raise RuntimeError("Expected the initial online tracker snapshot")
                request(pinned, f"host:transport-id:{before}")
                first.shutdown(socket.SHUT_RDWR)
                first.close()
                observe_reconnect(path, tcp, address, before, tracker, pinned)


def observe_reconnect(path, tcp, address, before, tracker, pinned):
    with closing(accept_peer(tcp)) as second:
        greet_peer(second)
        after = online_id(path, address)
        print(f"Transport IDs before and after reconnect: {before}, {after}")
        if before != after:
            raise RuntimeError("The reconnect did not retain the transport ID")

        try:
            request(pinned, SERVICE)
        except (EOFError, ConnectionResetError, BrokenPipeError, RequestRejected) as exc:
            print(f"Old selected socket rejected service: {type(exc).__name__}")
        else:
            raise RuntimeError("The old selected socket accepted a service request")

        with smart_socket(path) as fresh:
            request(fresh, f"host:transport-id:{before}")
            send_request(fresh, SERVICE)
            command, local_id, payload = read_packet(second)
            if command != b"OPEN" or payload.rstrip(b"\0") != SERVICE.encode("ascii"):
                raise RuntimeError("Expected the service OPEN on the second connection")
            send_packet(second, b"OKAY", 1, local_id)
            expect_okay(fresh)
            print("Fresh selection reached the second TCP connection before tracker read")

        states = []
        for _ in range(10):
            snapshot = read_frame(tracker)
            if re.search(rb"\sdevice\s", snapshot):
                states.append("online")
                break
            states.append("non-online" if snapshot else "empty")
        print("Tracker snapshots read after the service request:", ", ".join(states))
        if len(states) < 2 or states[-1] != "online":
            raise RuntimeError("Expected a disconnect snapshot followed by reconnect")


def main():
    with tempfile.TemporaryDirectory(prefix="adb-pin-", dir="/tmp") as directory:
        with socket.socket() as tcp, socket.socket(socket.AF_UNIX) as listener:
            tcp.bind(("127.0.0.1", 0))
            tcp.listen()
            tcp.settimeout(TIMEOUT)
            address = f"127.0.0.1:{tcp.getsockname()[1]}"
            path = os.path.join(directory, "adb.sock")
            listener.bind(path)
            listener.listen()
            env = dict(os.environ)
            env.update(
                HOME=directory,
                ANDROID_USER_HOME=directory,
                ADB_LOCAL_TRANSPORT_MAX_PORT="0",
                ADB_MDNS_AUTO_CONNECT="",
            )
            fd = listener.fileno()
            server = subprocess.Popen(
                ["adb", "-L", f"acceptfd:{fd}", "server", "nodaemon"],
                pass_fds=(fd,),
                env=env,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                start_new_session=True,
            )
            try:
                probe(path, tcp, address)
            finally:
                server.terminate()
                try:
                    server.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait()
                print("Owned ADB server stopped and reaped")


if __name__ == "__main__":
    main()
