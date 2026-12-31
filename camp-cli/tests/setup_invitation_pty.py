"""Run with CAMP_TEST_CLI=/absolute/path/to/camp python3 camp-cli/tests/setup_invitation_pty.py."""
import os
import pty
import select
import subprocess
import sys
import tempfile
import threading
import time
from contextlib import ExitStack
from http.server import BaseHTTPRequestHandler, HTTPServer

CLI = os.environ["CAMP_TEST_CLI"]
MARKER = b"queued input\n"
PROMPT = b"Invitation code:"


class RequireInvitation(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        self.server.requests.append(time.monotonic())
        self.send_response(403)
        self.end_headers()
        self.wfile.write(b'{"error":"invitation_required"}')


def check(server, args, source, prompt=False):
    with ExitStack() as stack:
        home = stack.enter_context(tempfile.TemporaryDirectory())
        env = dict(HOME=home, USERPROFILE=home, PATH=os.environ["PATH"],
                   CAMP_CLIENT_CONFIG_DIR=home + "/private", XDG_CONFIG_HOME=home + "/config")
        if source == "file":
            stdin = stack.enter_context(tempfile.TemporaryFile())
            stdin.write(MARKER)
            stdin.seek(0)
        elif source == "pipe":
            stdin, writer = os.pipe()
            stack.callback(os.close, stdin)
            with os.fdopen(writer, "wb") as stream:
                stream.write(MARKER)
        else:
            master, stdin = pty.openpty()
            stack.callback(os.close, master)
            stack.callback(os.close, stdin)
            if source == "queued":
                os.write(master, MARKER)
                assert select.select([stdin], [], [], 1)[0], "marker not queued"
            elif prompt:
                os.write(master, b"\n")

        server.requests.clear()
        cmd = [CLI, *args, "--server", f"http://127.0.0.1:{server.server_port}", "--profile", "work"]
        result = subprocess.run(cmd, stdin=stdin, capture_output=True, env=env, cwd=home, timeout=5)
        finished = time.monotonic()
        assert result.returncode == 1 and not result.stdout, args
        assert len(server.requests) == 1, args
        if prompt:
            assert PROMPT in result.stderr, args
            return
        if source == "empty":
            assert finished - server.requests[0] <= 1, args
        else:
            # Inherit the same descriptor, without reopening or rewinding it.
            assert select.select([stdin], [], [], 0.1)[0], (args, source, "input lost")
            reader = subprocess.run(
                [sys.executable, "-c", "import os; os.write(1, os.read(0, 128))"],
                stdin=stdin, capture_output=True, timeout=3, check=True,
            )
            assert reader.stdout == MARKER, (args, source, "input lost")
        assert PROMPT not in result.stderr, args
        assert b"this Camp requires an invitation; use --invite-stdin" in result.stderr, args


with HTTPServer(("127.0.0.1", 0), RequireInvitation) as server:
    server.requests = []
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        for entry in (["setup", "--clients", "codex"], ["client", "setup", "codex"]):
            for output in ([], ["--json"]):
                for source in ("queued", "empty", "file", "pipe"):
                    check(server, entry + output + ["--non-interactive"], source)
                for flag in ([], ["--non-interactive=false"]):
                    check(server, entry + output + flag, "empty", prompt=True)
        for entry in (["connect", "codex"], ["client", "connect", "codex"]):
            check(server, entry, "empty", prompt=True)
    finally:
        server.shutdown()
        thread.join()
print("Invitation input and prompt controls passed")
