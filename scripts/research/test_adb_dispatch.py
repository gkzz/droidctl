"""Regression tests for the synthetic ADB dispatch probe."""

import importlib.util
from pathlib import Path
import unittest
from unittest.mock import Mock, patch

spec = importlib.util.spec_from_file_location(
    "continuity", Path(__file__).with_name("adb-transport-continuity.py")
)
probe = importlib.util.module_from_spec(spec)
spec.loader.exec_module(probe)


class DispatchTest(unittest.TestCase):
    def test_replay_stops_probe_before_stale_request(self):
        peer = object()
        with (
            patch.object(probe.select, "select", side_effect=[([peer], [], [])] + [([], [], [])] * 3),
            patch.object(probe, "read_packet", return_value=(b"OPEN", 1, b"shell:echo droidctl-pending")),
            patch.object(probe, "expect_okay", side_effect=EOFError),
            patch.object(probe, "request", side_effect=EOFError) as stale,
        ):
            with self.assertRaisesRegex(RuntimeError, "droidctl-pending"):
                probe.verify_replacement_peer(None, peer, None, 1, object())
            stale.assert_not_called()

    def test_stale_timeout_still_checks_for_delivery(self):
        peer = object()
        with (
            patch.object(probe.select, "select", side_effect=[([peer], [], []), ([], [], [])]),
            patch.object(probe, "read_packet", return_value=(b"OPEN", 1, probe.STALE_SERVICE.encode())),
            patch.object(probe, "request", side_effect=TimeoutError),
        ):
            with self.assertRaisesRegex(RuntimeError, "droidctl-stale"):
                probe.verify_replacement_peer(None, peer, None, 1)

    def test_timeout_without_evidence_stays_inconclusive(self):
        with (
            patch.object(probe, "observe_peer"),
            patch.object(probe, "request", side_effect=TimeoutError),
        ):
            with self.assertRaises(TimeoutError):
                probe.verify_replacement_peer(None, None, None, 1)

    def test_pending_timeout_without_replay_is_inconclusive(self):
        with (
            patch.object(probe, "observe_peer"),
            patch.object(probe, "expect_okay", side_effect=TimeoutError),
            patch.object(probe, "request") as stale,
        ):
            with self.assertRaises(TimeoutError):
                probe.verify_replacement_peer(None, None, None, 1, object())
            stale.assert_not_called()

    def test_replay_during_pending_wait_stops_stale_request(self):
        for outcome in (TimeoutError, EOFError, probe.RequestRejected):
            with self.subTest(outcome=outcome):
                peer = object()
                with (
                    patch.object(probe.select, "select", side_effect=[
                        ([], [], []), ([peer], [], []), ([], [], []),
                    ]),
                    patch.object(probe, "read_packet", return_value=(
                        b"OPEN", 1, b"shell:echo droidctl-pending",
                    )),
                    patch.object(probe, "expect_okay", side_effect=outcome) as wait,
                    patch.object(probe, "request") as stale,
                ):
                    pending = object()
                    with self.assertRaisesRegex(RuntimeError, "droidctl-pending"):
                        probe.verify_replacement_peer(None, peer, None, 1, pending)
                    wait.assert_called_once_with(pending)
                    stale.assert_not_called()

    def test_pending_okay_is_unexpected(self):
        with (
            patch.object(probe, "observe_peer"),
            patch.object(probe, "expect_okay"),
            patch.object(probe, "request") as stale,
        ):
            with self.assertRaisesRegex(RuntimeError, "Unexpected OKAY"):
                probe.verify_replacement_peer(None, None, None, 1, object())
            stale.assert_not_called()

    def test_rejected_pending_allows_both_replacement_controls(self):
        peer = Mock()
        peer.getsockname.return_value = ("127.0.0.1", 1234)

        def record(path, transport_id, conn, received, marker, label):
            received.append(marker.encode())

        with (
            patch.object(probe, "observe_peer"),
            patch.object(probe, "expect_okay", side_effect=probe.RequestRejected),
            patch.object(probe, "request", side_effect=EOFError) as stale,
            patch.object(probe, "online_id", return_value=1),
            patch.object(probe, "verify_open", side_effect=record) as opened,
        ):
            pinned = object()
            probe.verify_replacement_peer(None, peer, pinned, 1, object())
            stale.assert_called_once_with(pinned, probe.STALE_SERVICE)
            self.assertEqual(
                [call.args[4] for call in opened.call_args_list],
                ["shell:echo droidctl-delayed-selection", probe.FRESH_SERVICE],
            )
