#!/usr/bin/env python3
"""Clean npm installation smoke against local, unpublished release artifacts.
Usage: python3 scripts/smoke-release.py ARTIFACT_DIRECTORY v0.1.0
Requires native camp/camp-server archive and runtime archive with checksums.
All configuration, credentials, npm cache and workspace data are temporary.
"""
import functools
import hashlib
import http.server
import json
import os
from pathlib import Path
import selectors
import shutil
import socket
import subprocess
import sys
import tempfile
import threading

ROOT = Path(__file__).resolve().parents[1]


def run(args, cwd, env):
    result = subprocess.run(args, cwd=cwd, env=env, text=True, capture_output=True, timeout=180)
    if result.returncode:
        raise RuntimeError(f"{args[0]} failed: {result.stderr}\n{result.stdout}")
    return result.stdout


def mcp_check(command, args, cwd, env):
    proc = subprocess.Popen([command, *args], cwd=cwd, env=env, text=True,
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    selector = selectors.DefaultSelector()
    selector.register(proc.stdout, selectors.EVENT_READ)

    def request(method, params, ident):
        proc.stdin.write(json.dumps(dict(jsonrpc="2.0", id=ident, method=method, params=params)) + "\n")
        proc.stdin.flush()
        while True:
            if not selector.select(60):
                raise RuntimeError("MCP response timeout")
            line = proc.stdout.readline()
            if not line:
                raise RuntimeError("MCP bridge exited")
            response = json.loads(line)
            if response.get("id") == ident:
                if "error" in response:
                    raise RuntimeError(str(response["error"]))
                return response["result"]

    def tool(name, arguments, ident):
        result = request("tools/call", dict(name=name, arguments=arguments), ident)
        if result.get("isError"):
            raise RuntimeError(str(result))
        if result.get("structuredContent") is not None:
            return result["structuredContent"]
        return json.loads(next(c["text"] for c in result["content"] if c.get("type") == "text"))

    try:
        request("initialize", dict(protocolVersion="2025-03-26", capabilities={},
                                  clientInfo=dict(name="camp-release-smoke", version="1")), 1)
        proc.stdin.write(json.dumps(dict(jsonrpc="2.0", method="notifications/initialized")) + "\n")
        proc.stdin.flush()
        tools = request("tools/list", {}, 2)
        assert {t["name"] for t in tools["tools"]} == {"map", "start", "run"}
        tool("map", {}, 3)
        session = tool("start", {"primary_space": "workspace"}, 4)
        result = tool("run", dict(session_id=session["session_id"], operation_id="release-smoke",
                                  code="from camp_sdk import camp\ncamp.write('/smoke/release', 'installed through npm')\n{'saved': True}"), 5)
        assert result["status"] == "completed", result
    finally:
        selector.close()
        proc.terminate()
        try:
            proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()


def check_managed_runtime_upgrade(command, client, env):
    config_path = Path(env["CAMP_CONFIG"])
    config = json.loads(config_path.read_text())
    original = config["runner"].copy()
    old_runtime = Path(env["CAMP_CLIENT_CONFIG_DIR"]) / "runtimes/runtime-v0.0.0-smoke/runtime"
    (old_runtime / "adapter").mkdir(parents=True)
    (old_runtime / "bin").mkdir()
    (old_runtime / "manifest.json").write_text(json.dumps({"version": "v0.0.0"}))
    old_script = old_runtime / "adapter/camp_runner.py"
    old_script.write_text("raise RuntimeError('obsolete Camp adapter')\n")
    for field in ("python", "monty"):
        executable = old_runtime / "bin" / field
        executable.symlink_to(config_path.parent / original[field])
        config["runner"][field] = str(executable)
    config["runner"]["script"] = str(old_script)
    config_path.write_text(json.dumps(config))
    run([command, "down"], client, env)
    run([command, "setup", "--clients", "cursor"], client, env)
    assert json.loads(config_path.read_text())["runner"] == original
    common = ["--profile", "local", "--space", "workspace", "--json"]
    activity = json.loads(run([command, "workspace", "activity", *common], client, env))
    assert any(event["path"] == "/smoke/release" for event in activity["items"]), activity
    event = next(event for event in activity["items"] if event["path"] == "/smoke/release")
    review_args = [*common, "--document", event["document_id"]]
    session = json.loads(run([command, "workspace", "review", "start", *review_args], client, env))
    review = json.loads(run([command, "workspace", "review", "list", *review_args,
                             "--session", session["session_id"]], client, env))
    assert review["items"] == [], review
    mod_env = dict(env, HERDR_APP_HOME=str(client.parent / "herdr"))
    run([command, "client", "herdr", "install", "--profile", "local"], client, mod_env)
    draft_dir = Path(mod_env["HERDR_APP_HOME"]) / "data/camp-review-drafts"
    draft = draft_dir / (session["session_id"] + ".txt")
    draft.write_text("x" * 2800)
    post = [command, "workspace", "review", "comment", *review_args,
            "--session", session["session_id"], "--revision", event["revision"],
            "--operation-id", "post-review", "--herdr-draft"]
    rejected = subprocess.run(post, cwd=client, env=mod_env, text=True, capture_output=True, timeout=30)
    assert rejected.returncode and json.loads(rejected.stdout)["error_code"] == "review_rejected", rejected
    session = json.loads(run([command, "workspace", "review", "start", *review_args], client, env))
    (draft_dir / (session["session_id"] + ".txt")).write_text("Review after upgrade")
    post[post.index("--session") + 1] = session["session_id"]
    posted = json.loads(run(post, client, mod_env))
    assert posted["status"] == "committed" and json.loads(run(post, client, mod_env))["id"] == posted["id"]


def check_update_command(command, client, env, package_dir, package, tarball):
    work = client.parent
    releases = work / "releases"
    tarball_path = package_dir / tarball
    shutil.copy2(tarball_path, releases / "npm-package.tgz")
    registry = env["CAMP_RELEASE_BASE"]
    npm_version = package["version"]
    metadata = dict(package, dist={
        "tarball": registry + "/npm-package.tgz",
        "shasum": hashlib.sha1(tarball_path.read_bytes()).hexdigest(),
    })
    (releases / package["name"]).write_text(json.dumps({
        "name": package["name"], "dist-tags": {"latest": npm_version, "next": npm_version},
        "versions": {npm_version: metadata},
    }))
    update_env = dict(env, npm_config_registry=registry)
    output = run([command, "update"], client, update_env)
    assert "workspace migrations complete" in output, output
    assert (Path(env["CAMP_INSTALL_DIR"]) / "active-release").read_text().strip() == npm_version
    old_wrapper = work / "previous-launcher"
    shutil.copytree(package_dir, old_wrapper)
    (old_wrapper / "package.json").write_text(json.dumps(dict(package, version="0.0.0")))
    output = run(["node", str(old_wrapper / "bin/camp.js"), "--version"], client, env)
    assert "v" + npm_version in output, output
    report = json.loads(run([command, "doctor", "--write", "--json"], client, env))
    assert any("write/read check passed" in row.get("detail", "") for row in report), report


class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass


def main():
    artifacts = Path(sys.argv[1]).resolve()
    version = sys.argv[2]
    assert version.startswith("v"), "use the exact release tag (v0.1.0)"
    package = json.loads((ROOT / "installer/npm/package.json").read_text())
    assert version == "v" + package["version"], "npm and release versions differ"
    with tempfile.TemporaryDirectory(prefix="camp release smoke ") as tmp:
        work = Path(tmp).resolve()
        releases = work / "releases" / version
        releases.mkdir(parents=True)
        for archive in artifacts.glob("*.tar.gz"):
            expected = archive.with_name(archive.name + ".sha256").read_text().split()[0]
            assert hashlib.sha256(archive.read_bytes()).hexdigest() == expected
            shutil.copy2(archive, releases)
            shutil.copy2(archive.with_name(archive.name + ".sha256"), releases)
        handler = functools.partial(QuietHandler, directory=str(work / "releases"))
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        env = os.environ.copy()
        # No inherited checkout/runtime/credential settings can make this pass.
        for key in list(env):
            if key.startswith("CAMP_") or key in ("CODEX_HOME", "CLAUDE_CONFIG_DIR"):
                del env[key]
        home = work / "home"
        home.mkdir()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        base = f"http://127.0.0.1:{server.server_port}"
        env.update(CAMP_RELEASE_BASE=base, CAMP_RUNTIME_BASE=base,
                   HOME=str(home), USERPROFILE=str(home),
                   XDG_CONFIG_HOME=str(home / ".config"),
                   CAMP_CONFIG=str(work / "config/camp.json"),
                   CAMP_CLIENT_CONFIG_DIR=str(work / "private"),
                   XDG_CACHE_HOME=str(work / "cache"),
                   CAMP_INSTALL_DIR=str(work / "install"),
                   CAMP_LISTEN=f"127.0.0.1:{port}",
                   npm_config_cache=str(work / "npm-cache"), npm_config_update_notifier="false")
        pkg = work / "package"
        shutil.copytree(ROOT / "installer/npm", pkg, ignore=shutil.ignore_patterns("vendor-*", "*.tgz", "node_modules"))
        shutil.copy2(ROOT / "README.md", pkg)
        shutil.copy2(ROOT / "LICENSE", pkg)
        packed = json.loads(run(["npm", "pack", "--json", "--ignore-scripts"], pkg, env))
        tarball = (packed[0] if isinstance(packed, list) else packed[package["name"]])["filename"]
        client = work / "client"
        client.mkdir()
        command = ["npx", "--yes", "--package", str(pkg / tarball), "camp"]
        launcher = None
        try:
            print(f"Native hostname length: {len(socket.gethostname().encode())} bytes", flush=True)
            run([*command, "setup", "--clients", "cursor"], client, env)
            profile = json.loads((work / "private/profiles/profile-local.json").read_text())
            entry = json.loads((home / ".cursor/mcp.json").read_text())["mcpServers"]["agent-camp"]
            assert not list(client.iterdir()), "user setup must leave the current directory untouched"
            launcher = entry["command"]
            assert Path(launcher).is_absolute() and str(work / "install") in launcher
            assert version in run([launcher, "--version"], client, env)
            hooks = json.loads((home / ".cursor/hooks.json").read_text())
            hook = hooks["hooks"]["sessionStart"][0]["command"]
            context = json.loads(run(["sh", "-c", hook], client, env))
            assert "using-agent-camp" in context["additional_context"], context
            reports = json.loads(run([launcher, "doctor", "--write", "--json"], client, env))
            assert any("write/read check passed" in r.get("detail", "") for r in reports), reports
            shutil.rmtree(work / "npm-cache")
            mcp_check(launcher, entry["args"], client, env)
            check_managed_runtime_upgrade(launcher, client, env)
            check_update_command(launcher, client, env, pkg, package, tarball)
            assert not list(client.iterdir()), "user reconnect must leave the current directory untouched"
            again = json.loads((work / "private/profiles/profile-local.json").read_text())
            assert again["agent_id"] == profile["agent_id"] and again["user_id"] == profile["user_id"]
            print("release smoke passed: npm install, user setup, startup hook, real SDK write, MCP after cache removal, managed runtime upgrade, camp update, stable reconnect")
        finally:
            if launcher:
                subprocess.run([launcher, "down"], cwd=client, env=env, capture_output=True, timeout=20)
            # Also stop a service started by setup before a later integration failed.
            for pidfile in (work / "config").rglob("server.pid"):
                try:
                    os.kill(int(pidfile.read_text()), 15)
                except (OSError, ValueError):
                    pass
            server.shutdown()
            server.server_close()


if __name__ == "__main__":
    main()
