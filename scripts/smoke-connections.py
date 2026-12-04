#!/usr/bin/env python3
"""Exercise local setup, invited and public devices in disposable homes.

Build camp and camp-server side by side, then run this from a source checkout:
    python3 scripts/smoke-connections.py /tmp/camp-candidate
Uses the repository runner; never edits the real user's profiles or harnesses.
"""
import json
import os
from pathlib import Path
import select
import socket
import subprocess
import sys
import tempfile
import urllib.request

ROOT = Path(__file__).resolve().parent.parent
BIN = Path(sys.argv[1]).resolve()
CAMP = str(BIN / "camp")


def run(args, env, input_text=None):
    result = subprocess.run([CAMP, *args], cwd=ROOT, env=env, input=input_text,
                            text=True, capture_output=True, timeout=60)
    if result.returncode:
        raise RuntimeError(f"Camp {args[0]} failed: {result.stderr}")
    return result.stdout


def home_env(home):
    env = {key: value for key, value in os.environ.items()
           if not key.startswith("CAMP_") and key not in
           {"CODEX_HOME", "HERMES_HOME", "CLAUDE_CONFIG_DIR", "XDG_CONFIG_HOME"}}
    env.update(HOME=str(home), USERPROFILE=str(home),
               XDG_CONFIG_HOME=str(home / ".config"),
               CAMP_CLIENT_CONFIG_DIR=str(home / ".config/camp"))
    (home / ".hermes").mkdir(parents=True)
    (home / ".hermes/SOUL.md").write_text("# Preserve this device identity\n")
    return env


def bridge_map(env):
    process = subprocess.Popen([CAMP, "bridge", "--profile", "work"],
                               env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                               stderr=subprocess.PIPE, text=True)

    def request(value, response=True):
        process.stdin.write(json.dumps(value) + "\n")
        process.stdin.flush()
        if not response:
            return None
        if not select.select([process.stdout], [], [], 20)[0]:
            raise RuntimeError("MCP bridge timed out")
        return json.loads(process.stdout.readline())

    try:
        result = request({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
            "protocolVersion": "2025-03-26", "capabilities": {},
            "clientInfo": {"name": "onboarding-smoke", "version": "1"}}})
        assert "result" in result
        request({"jsonrpc": "2.0", "method": "notifications/initialized"}, False)
        result = request({"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}})
        assert {"map", "start", "run"} <= {item["name"] for item in result["result"]["tools"]}
        result = request({"jsonrpc": "2.0", "id": 3, "method": "tools/call",
                          "params": {"name": "map", "arguments": {}}})
        assert not result["result"].get("isError")
    finally:
        process.terminate()
        process.wait(timeout=5)


with tempfile.TemporaryDirectory(prefix="camp-connections-") as temp:
    root = Path(temp)
    server_home, laptop_home = root / "server", root / "laptop"
    server_env, laptop_env = home_env(server_home), home_env(laptop_home)
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]
    url = f"http://127.0.0.1:{port}"
    config = server_home / ".config/camp/camp.json"
    config.parent.mkdir(parents=True, exist_ok=True)
    config.write_text(json.dumps({"schema_version": 1, "server": {"listen": f"127.0.0.1:{port}"},
                                 "storage": {"mode": "file", "root": "camp-data/objects"},
                                 "registration": {"mode": "disabled", "starter_workspace": "workspace"}}))
    server_env["CAMP_CONFIG"] = str(config)
    try:
        run(["setup", "--name", "smoke-host", "--clients", "codex,hermes"], server_env)
        profile_path = server_home / ".config/camp/profiles/profile-local.json"
        local_id = json.loads(profile_path.read_text())["agent_id"]
        run(["setup", "--name", "smoke-host", "--clients", "codex,hermes"], server_env)
        assert json.loads(profile_path.read_text())["agent_id"] == local_id
        invitation = run(["invite", "create", "--public-url", url], server_env)
        code = next(line[6:] for line in invitation.splitlines() if line.startswith("Code: "))
        run(["setup", "--clients", "codex,hermes", "--server", url, "--profile", "work", "--invite-stdin"],
            laptop_env, code + "\n")
        laptop_profile = laptop_home / ".config/camp/profiles/profile-work.json"
        agent_id = json.loads(laptop_profile.read_text())["agent_id"]
        assert agent_id != local_id
        run(["connect", "codex", "hermes", "--profile", "work"], laptop_env)
        assert json.loads(laptop_profile.read_text())["agent_id"] == agent_id
        assert not (laptop_home / ".config/camp/camp.json").exists()
        assert not (laptop_home / ".config/camp/runtimes").exists()
        assert "Preserve this device identity" in (laptop_home / ".hermes/SOUL.md").read_text()
        report = run(["doctor", "--profile", "work", "--write"], laptop_env)
        assert "write/read check passed" in report
        bridge_map(laptop_env)
        # Closed registration remains closed after invitations and reconnects.
        request = urllib.request.Request(url + "/v1/agents/register", data=b'{"name":"outsider"}',
                                         headers={"Content-Type": "application/json"})
        try:
            urllib.request.urlopen(request)
            raise AssertionError("public registration unexpectedly opened")
        except urllib.error.HTTPError as error:
            assert error.code == 403
        # Public admission uses the same connect flow, without a code or stdin.
        run(["down"], server_env)
        cfg = json.loads(config.read_text())
        cfg["registration"]["mode"] = "open"
        config.write_text(json.dumps(cfg))
        run(["up"], server_env)
        public_home = root / "public-device"
        public_env = home_env(public_home)
        public_args = ["connect", "codex", "hermes", "--server", url, "--profile", "work"]
        run(public_args, public_env, "")
        public_profile = public_home / ".config/camp/profiles/profile-work.json"
        public_identity = json.loads(public_profile.read_text())
        assert public_identity["agent_id"] not in {local_id, agent_id}
        assert public_identity["user_id"] != json.loads(profile_path.read_text())["user_id"]
        run(public_args, public_env, "")
        assert json.loads(public_profile.read_text()) == public_identity
        for rel in [".codex/config.toml", ".hermes/config.yaml",
                    ".agents/skills/using-agent-camp/SKILL.md",
                    ".hermes/skills/using-agent-camp/SKILL.md"]:
            assert (public_home / rel).is_file(), rel
        assert not (public_home / ".config/camp/camp.json").exists()
        assert not (public_home / ".config/camp/runtimes").exists()
        assert "Preserve this device identity" in (public_home / ".hermes/SOUL.md").read_text()
        assert "write/read check passed" in run(["doctor", "--profile", "work", "--write"], public_env)
        bridge_map(public_env)
        # Closing admission does not revoke an already-connected public device.
        run(["down"], server_env)
        cfg["registration"]["mode"] = "disabled"
        config.write_text(json.dumps(cfg))
        run(["up"], server_env)
        run(public_args, public_env, "")
        assert json.loads(public_profile.read_text()) == public_identity
        bridge_map(public_env)
        print("PASS: local setup, invited and public devices, Codex + Hermes, stable reconnect, SDK write/read, MCP bridge, retained access after closing admission")
    finally:
        run(["down"], server_env)
