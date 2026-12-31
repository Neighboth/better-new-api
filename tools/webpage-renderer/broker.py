#!/usr/bin/env python3
"""Narrow host launcher: fixed isolated reader image, private Unix socket only.

The API retains the SSRF-checked resource broker; browser containers have no
network. This service never accepts Docker arguments or filesystem paths from
clients. Run under the supplied systemd service, not in the API container.
"""
import json
import os
import selectors
import socket
import struct
import subprocess
import threading
import time
import uuid
from urllib.parse import urlsplit

SOCKET = os.environ["WEBPAGE_RENDERER_SOCKET"]
IMAGE = os.environ["WEBPAGE_RENDERER_IMAGE"]
SECCOMP = os.environ["WEBPAGE_RENDERER_SECCOMP"]
CLIENT_UID = int(os.environ.get("WEBPAGE_RENDERER_CLIENT_UID", "10001"))
SLOTS = threading.BoundedSemaphore(2)
if "@sha256:" not in IMAGE or not os.path.isfile(SECCOMP):
    raise SystemExit("a pinned reader image and seccomp profile are required")


def serve(conn):
    process = None
    name = "webpage-render-" + uuid.uuid4().hex
    try:
        conn.settimeout(5)
        _, uid, _ = struct.unpack("3i", conn.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12))
        if uid != CLIENT_UID:
            return
        first = bytearray()
        while not first.endswith(b"\n") and len(first) <= 16384:
            part = conn.recv(1)
            if not part:
                return
            first.extend(part)
        start = json.loads(first)
        if set(start) - {"type", "url"} or start.get("type") != "start" or not isinstance(start.get("url"), str) or urlsplit(start["url"]).scheme not in ("http", "https"):
            return
        args = ["/usr/bin/docker", "run", "--rm", "--pull=never", "--name", name, "-i",
                "--network=none", "--read-only", "--memory=512m", "--memory-swap=512m",
                "--cpus=1", "--pids-limit=128", "--cap-drop=ALL",
                "--security-opt=no-new-privileges", "--security-opt=seccomp=" + SECCOMP,
                "--user=1000:1000", "--tmpfs=/tmp:rw,nosuid,nodev,size=64m", "--shm-size=64m",
                "--env=HOME=/tmp", "--entrypoint=node", IMAGE, "/app/render.mjs"]
        process = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                   stderr=subprocess.DEVNULL, bufsize=0, close_fds=True)
        process.stdin.write(first)
        conn.setblocking(False)
        os.set_blocking(process.stdout.fileno(), False)
        os.set_blocking(process.stdin.fileno(), False)
        # Multiplex with bounded buffers and a fixed lifetime. A client cannot
        # fill a pipe indefinitely or leave an orphan browser after disconnect.
        incoming, outgoing = bytearray(), bytearray()
        browser_eof = False
        deadline, transferred = time.monotonic() + 30, 0
        with selectors.DefaultSelector() as ready:
            ready.register(conn, selectors.EVENT_READ, "client")
            ready.register(process.stdout, selectors.EVENT_READ, "browser")
            while time.monotonic() < deadline and transferred < 128 * 1024 * 1024:
                for event, _ in ready.select(.05):
                    if event.data == "client":
                        chunk = conn.recv(32768)
                        if not chunk:
                            return
                        incoming.extend(chunk)
                    else:
                        chunk = process.stdout.read(32768)
                        if not chunk:
                            browser_eof = True
                            ready.unregister(process.stdout)
                        outgoing.extend(chunk)
                    transferred += len(chunk)
                if len(incoming) > 16 * 1024 * 1024 or len(outgoing) > 16 * 1024 * 1024:
                    return
                if incoming:
                    try:
                        written = os.write(process.stdin.fileno(), incoming)
                        del incoming[:written]
                    except BlockingIOError:
                        pass
                if outgoing:
                    try:
                        written = conn.send(outgoing)
                        del outgoing[:written]
                    except BlockingIOError:
                        pass
                if browser_eof and not outgoing:
                    return
    except (OSError, ValueError, TypeError):
        pass
    finally:
        conn.close()
        if process is not None:
            try:
                subprocess.run(["/usr/bin/docker", "rm", "--force", name], stdout=subprocess.DEVNULL,
                               stderr=subprocess.DEVNULL, timeout=8, check=False)
                process.kill()
                process.communicate(timeout=3)
            except (OSError, subprocess.TimeoutExpired):
                process.kill()
        SLOTS.release()


os.makedirs(os.path.dirname(SOCKET), mode=0o750, exist_ok=True)
os.chown(os.path.dirname(SOCKET), 0, CLIENT_UID)
os.chmod(os.path.dirname(SOCKET), 0o750)
if os.path.lexists(SOCKET):
    raise SystemExit("socket already exists; remove a confirmed stale socket before starting")
with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as listener:
    listener.bind(SOCKET)
    os.chown(SOCKET, CLIENT_UID, -1)
    os.chmod(SOCKET, 0o600)
    listener.listen(8)
    try:
        while True:
            client, _ = listener.accept()
            if SLOTS.acquire(blocking=False):
                threading.Thread(target=serve, args=(client,), daemon=True).start()
            else:
                client.close()
    finally:
        os.unlink(SOCKET)
