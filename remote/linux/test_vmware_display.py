# SPDX-License-Identifier: AGPL-3.0-only
"""Use a local socket pair and a fake DRM device. No display changes or root."""
import ctypes
import importlib.util
import os
from pathlib import Path
import socket
import struct
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("vmware_display", Path(__file__).with_name("vmware-display.py"))
vm = importlib.util.module_from_spec(spec)
spec.loader.exec_module(vm)


class DisplayLeaseTest(unittest.TestCase):
    def setUp(self):
        directory = self.enterContext(tempfile.TemporaryDirectory())
        self.root = Path(directory)
        self.enterContext(patch.object(vm, "DRM", self.root))
        for name in vm.EXTENDED:
            out = self.root / name
            out.mkdir()
            (out / "status").write_text("disconnected")
        first = self.root / vm.SINGLE[0]
        (first / "status").write_text("connected")
        (first / "modes").write_text("1618x960\n")
        self.second = self.root / vm.EXTENDED[1] / "status"
        self.calls = []

    def ioctl(self, fd, request, arg):
        self.assertEqual(request, vm.UPDATE_LAYOUT)
        n, pad, address = struct.unpack("=IIQ", arg)
        self.assertIn(n, (1, 2))
        self.assertEqual(pad, 0)
        rects = list(struct.iter_unpack("=iiII", ctypes.string_at(address, 16 * n)))
        self.calls.append(rects)
        self.second.write_text("connected" if n == 2 else "disconnected")

    def run_lease(self, payload=b"1618 960 1920 1080\n\x00", uid=None, fail=False):
        server, client = socket.socketpair()
        with server, client, patch.object(vm.os, "open", return_value=os.dup(server.fileno())) as device, \
                patch.object(vm.fcntl, "ioctl", side_effect=PermissionError if fail else self.ioctl):
            try:
                client.settimeout(1)
                client.sendall(payload)
                client.shutdown(socket.SHUT_WR)
                vm.lease(server, os.getuid() if uid is None else uid)
                if not device.called:
                    return b""
                server.shutdown(socket.SHUT_WR)
                return client.recv(8, socket.MSG_WAITALL)
            finally:
                if not device.called:
                    os.close(device.return_value)

    def test_close(self):
        self.assertEqual(self.run_lease(), b"10")
        first = (0, 0, 1618, 960)
        self.assertEqual(self.calls, [[first, (1618, 0, 1920, 1080)], [first]])
        self.assertEqual(vm.connected(), vm.SINGLE)

    def test_eof(self):
        self.assertEqual(self.run_lease(b"1618 960 1280 720\n"), b"1")
        self.assertEqual(vm.connected(), vm.SINGLE)

    def test_reject_invalid_state(self):
        self.assertEqual(self.run_lease(uid=os.getuid()+1), b"")
        self.assertEqual(self.run_lease(b"1280 720 1920 1080\n"), b"")
        self.assertEqual(self.run_lease(b"1618 960 1024 768\n"), b"")
        self.second.write_text("connected")
        self.assertEqual(self.run_lease(), b"")
        self.assertEqual(self.calls, [])
        self.assertEqual(vm.connected(), vm.EXTENDED)

    def test_driver_failure(self):
        with self.assertRaises(PermissionError):
            self.run_lease(fail=True)
        self.assertEqual(vm.connected(), vm.SINGLE)


if __name__ == "__main__":
    unittest.main()
