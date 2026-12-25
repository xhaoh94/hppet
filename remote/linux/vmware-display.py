#!/usr/bin/python3 -I
# SPDX-License-Identifier: AGPL-3.0-only
"""Optional VMware-only display lease. No network, shell, capture or input."""
import ctypes
import fcntl
import os
from pathlib import Path
import signal
import socket
import struct
import sys
import time

# Linux vmwgfx_drm.h, DRM_IOW(DRM_COMMAND_BASE + DRM_VMW_UPDATE_LAYOUT, ...)
UPDATE_LAYOUT = 0x40106454
MODES = {(1280, 720), (1920, 1080), (2560, 1440), (3840, 2160)}
DRM = Path("/sys/class/drm")
SINGLE = ["card0-Virtual-1"]
EXTENDED = [*SINGLE, "card0-Virtual-2"]


def connected():
    return sorted(p.parent.name for p in DRM.glob("card0-*/status")
                  if p.read_text().strip() == "connected")


def wait_layout(expected):
    deadline = time.monotonic() + 1.2
    while connected() != expected:
        if time.monotonic() >= deadline:
            raise TimeoutError("VMware did not apply the requested layout")
        time.sleep(.05)


def layout(fd, first, second=None):
    # The extension is always directly to the right of the existing monitor.
    rects = struct.pack("=iiII", 0, 0, *first)
    if second is not None:
        rects += struct.pack("=iiII", first[0], 0, *second)
    buf = ctypes.create_string_buffer(rects)
    arg = struct.pack("=IIQ", len(rects) // 16, 0, ctypes.addressof(buf))
    fcntl.ioctl(fd, UPDATE_LAYOUT, arg)


def lease(c, uid):
    if struct.unpack("3i", c.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12))[1] != uid:
        return
    c.settimeout(2)
    with c.makefile("rb", buffering=0) as reader:
        request = reader.readline(40)
    if not request.endswith(b"\n"):
        return
    w, h, w2, h2 = map(int, request.split())
    if not (320 <= w <= 8192 and 200 <= h <= 8192 and (w2, h2) in MODES):
        return
    if connected() != SINGLE:
        return
    # The caller cannot choose an arbitrary device or resize the original output.
    original = (DRM / "card0-Virtual-1/modes").read_text().splitlines()
    if not original or original[0] != f"{w}x{h}":
        return
    fd = os.open("/dev/dri/card0", os.O_RDWR | os.O_CLOEXEC | os.O_NOFOLLOW)
    try:
        layout(fd, (w, h), (w2, h2))
        try:
            wait_layout(EXTENDED)
            c.sendall(b"1")
            c.settimeout(None)
            reply = c.recv(1)
        finally:
            if connected() == EXTENDED:
                layout(fd, (w, h))
                wait_layout(SINGLE)
        if reply and connected() == SINGLE:
            c.sendall(b"0")
    finally:
        os.close(fd)


def main():
    uid = int(sys.argv[1])
    if uid <= 0 or (DRM / "card0/device/driver").resolve().name != "vmwgfx":
        raise SystemExit("Requires a non-root desktop user and VMware vmwgfx")
    directory = Path(f"/run/hppet-vmware-{uid}")
    if directory.stat().st_uid != 0 or directory.stat().st_mode & 0o022:
        raise SystemExit("Unsafe socket directory")
    endpoint = directory / "screen.sock"
    endpoint.unlink(missing_ok=True)
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(str(endpoint))
        os.chmod(endpoint, 0o600)
        os.chown(endpoint, uid, -1)
        listener.listen(1)
        while True:
            c, _ = listener.accept()
            with c:
                try:
                    lease(c, uid)
                except (OSError, ValueError) as e:
                    print(e, file=sys.stderr, flush=True)
            time.sleep(.1)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    main()
