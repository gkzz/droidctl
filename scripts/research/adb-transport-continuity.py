#!/usr/bin/env python3
"""Probe one private ADB server and a synthetic loopback TCP peer."""

import argparse
import os
import platform
import re
import select
import shutil
import socket
import struct
import subprocess
import tempfile
import time
from contextlib import closing

PACKET = struct.Struct("<6I")
TIMEOUT = 8
STALE_SERVICE = "shell:echo droidctl-stale"
FRESH_SERVICE = "shell:echo droidctl-fresh"
PEER_OBSERVATION_SECONDS = 0.25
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


def report_transport_metadata(path, transport_id):
    try:
        devpath = query(path, f"host-transport-id:{transport_id}:get-devpath")
    except RequestRejected as exc:
        print(f"Transport devpath query rejected: {exc!r}")
    else:
        print(f"Transport devpath: {devpath!r}")
    with smart_socket(path) as conn:
        try:
            request(conn, "host:transport-local")
        except RequestRejected:
            print("Local transport selector rejected the sole transport")
        else:
            print("Local transport selector accepted the sole transport")


def probe(path, tcp, address, dispatch):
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
            report_transport_metadata(path, before)
            with smart_socket(path) as tracker, smart_socket(path) as pinned:
                request(tracker, "host:track-devices-l")
                if not re.search(rb"\sdevice\s", read_frame(tracker)):
                    raise RuntimeError("Expected the initial online tracker snapshot")
                request(pinned, f"host:transport-id:{before}")
                if dispatch:
                    probe_dispatch(path, tcp, address, before, tracker, pinned, first)
                else:
                    first.shutdown(socket.SHUT_RDWR)
                    first.close()
                    observe_reconnect(path, tcp, address, before, tracker, pinned)


def probe_dispatch(path, tcp, address, before, tracker, pinned, first):
    original = []
    control = "shell:echo droidctl-control"
    pending = "shell:echo droidctl-pending"
    verify_open(path, before, first, original, control, "Original")
    observe_peer(first, original, "Original")
    if original != [control.encode()]:
        raise RuntimeError(f"Unexpected control trace: {original!r}")

    with smart_socket(path) as client:
        request(client, f"host:transport-id:{before}")
        send_request(client, pending)
        # The OPEN itself is the barrier. Never acknowledge this stream.
        expect_open(first, original, pending, "Original")
        observe_peer(first, original, "Original")
        if original != [control.encode(), pending.encode()]:
            raise RuntimeError(f"Unexpected original trace: {original!r}")
        first.shutdown(socket.SHUT_RDWR)
        first.close()
        observe_reconnect(path, tcp, address, before, tracker, pinned, client)


def observe_reconnect(path, tcp, address, before, tracker, pinned, pending=None):
    with closing(accept_peer(tcp)) as second:
        greet_peer(second)
        after = online_id(path, address)
        print(f"Transport IDs before and after reconnect: {before}, {after}")
        if before != after:
            raise RuntimeError("The reconnect did not retain the transport ID")

        verify_replacement_peer(path, second, pinned, before, pending)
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


def receive_peer_packet(peer, received, label):
    command, local_id, payload = read_packet(peer)
    service = payload.rstrip(b"\0")
    if command == b"OPEN":
        received.append(service)
        print(f"{label} peer received OPEN: {service!r}", flush=True)
    return command, local_id, service


def observe_peer(peer, received, label="Replacement"):
    deadline = time.monotonic() + PEER_OBSERVATION_SECONDS
    while select.select([peer], [], [], max(0, deadline - time.monotonic()))[0]:
        receive_peer_packet(peer, received, label)
        if time.monotonic() >= deadline:
            break


def expect_open(peer, received, marker, label):
    while True:
        command, local_id, service = receive_peer_packet(peer, received, label)
        if command == b"CLSE":
            continue
        if command != b"OPEN" or service != marker.encode():
            raise RuntimeError(f"Expected {marker!r} on {label} peer")
        return local_id


def verify_open(path, transport_id, peer, received, marker, label):
    with smart_socket(path) as client:
        request(client, f"host:transport-id:{transport_id}")
        send_request(client, marker)
        local_id = expect_open(peer, received, marker, label)
        send_packet(peer, b"OKAY", 1, local_id)
        expect_okay(client)
        if marker != FRESH_SERVICE:
            print(f"Client received OKAY for {marker}")


def check_no_open(peer):
    received = []
    observe_peer(peer, received)
    if received:
        raise RuntimeError(f"Unexpected replacement OPEN before fresh selection: {received!r}")


def verify_replacement_peer(path, peer, pinned, fresh_id, pending=None):
    if pending is not None:
        check_no_open(peer)
        try:
            expect_okay(pending)
        except TimeoutError:
            print("Pending client outcome: INCONCLUSIVE (timeout)")
            raise
        except (EOFError, ConnectionResetError, RequestRejected) as exc:
            print(f"Pending client outcome: {type(exc).__name__}")
        else:
            raise RuntimeError("Unexpected OKAY for unacknowledged OPEN")
        finally:
            check_no_open(peer)

    try:
        request(pinned, STALE_SERVICE)
    except (EOFError, ConnectionResetError, BrokenPipeError, RequestRejected) as exc:
        print(f"Old selected socket rejected service: {type(exc).__name__}")
    else:
        raise RuntimeError("The old selected socket accepted a service request")
    finally:
        # A client timeout can leave an unacknowledged OPEN queued on the peer.
        check_no_open(peer)

    received = []
    expected = []
    if pending is not None:
        delayed = "shell:echo droidctl-delayed-selection"
        verify_open(path, fresh_id, peer, received, delayed, "Replacement")
        expected.append(delayed.encode())
        host, port = peer.getsockname()
        fresh_id = online_id(path, f"{host}:{port}")
    verify_open(path, fresh_id, peer, received, FRESH_SERVICE, "Replacement")
    expected.append(FRESH_SERVICE.encode())
    observe_peer(peer, received)
    if received != expected:
        raise RuntimeError(f"Unexpected replacement peer OPEN sequence: {received!r}")
    if pending is None:
        print("Replacement peer received only the fresh OPEN in the observation window")
    else:
        print("Replacement peer received only expected OPENs in the observation window")


def notify_emulator(path, port):
    with smart_socket(path) as conn:
        send_request(conn, f"host:emulator:{port}")
        conn.shutdown(socket.SHUT_WR)
        if conn.recv(1):
            raise RuntimeError("Unexpected emulator notification response")


def probe_emulator_registration(path, tcp):
    port = tcp.getsockname()[1]
    serial = f"emulator-{port - 1}"
    print(f"ADB server protocol: {query(path, 'host:version').decode('ascii')}")
    if query(path, "host:devices-l").strip():
        raise RuntimeError("Expected an empty private server before the probe")
    notify_emulator(path, port)
    with closing(accept_peer(tcp)) as first:
        greet_peer(first)
        before = online_id(path, serial)
        report_transport_metadata(path, before)
        with smart_socket(path) as pinned:
            request(pinned, f"host:transport-id:{before}")
            first.shutdown(socket.SHUT_RDWR)
            first.close()
            deadline = time.monotonic() + TIMEOUT
            while query(path, "host:devices-l").strip():
                if time.monotonic() >= deadline:
                    raise TimeoutError("Old emulator transport was not removed")
                time.sleep(0.05)
            notify_emulator(path, port)
            with closing(accept_peer(tcp)) as second:
                greet_peer(second)
                after = online_id(path, serial)
                print(f"Emulator-labeled transport IDs before and after registration: {before}, {after}")
                if before == after:
                    raise RuntimeError("Emulator registration kept the original transport ID")
                with smart_socket(path) as fresh:
                    try:
                        request(fresh, f"host:transport-id:{before}")
                    except RequestRejected:
                        print("Fresh smart socket rejected the original transport ID")
                    else:
                        raise RuntimeError("Original transport ID was still selectable")
                verify_replacement_peer(path, second, pinned, after)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--dispatch", action="store_true", help="disconnect before replying to OPEN")
    modes.add_argument(
        "--emulator-registration",
        action="store_true",
        help="compare IDs across explicit local-emulator registrations",
    )
    options = parser.parse_args()
    adb = shutil.which("adb")
    if adb is None:
        parser.error("adb is required on PATH")
    adb = os.path.abspath(adb)
    mode = "emulator-registration" if options.emulator_registration else "tcp-reconnect"
    if options.dispatch:
        mode = "dispatch"
    print(f"Probe mode: {mode}")
    print(f"Host: {platform.system()} {platform.machine()}")
    print(f"ADB executable: {adb}")
    banner = subprocess.check_output([adb, "version"], text=True, timeout=TIMEOUT)
    for line in banner.splitlines():
        if line.startswith("Version "):
            print(f"Platform-Tools {line}")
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
            with tempfile.TemporaryFile() as log:
                run_server(adb, fd, env, log, path, tcp, address, options)


def run_server(adb, fd, env, log, path, tcp, address, options):
    server = subprocess.Popen(
        [adb, "-L", f"acceptfd:{fd}", "server", "nodaemon"],
        pass_fds=(fd,),
        env=env,
        stdout=log,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    )
    try:
        if options.emulator_registration:
            probe_emulator_registration(path, tcp)
        else:
            probe(path, tcp, address, options.dispatch)
    except Exception:
        end = log.seek(0, os.SEEK_END)
        log.seek(max(0, end - 8192))
        print("ADB server log tail:", log.read().decode(errors="replace"), sep="\n")
        raise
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
