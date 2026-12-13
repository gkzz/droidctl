"""Regression tests for the synthetic ADB dispatch probe."""

import importlib.util
from pathlib import Path
import unittest
from unittest.mock import patch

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
