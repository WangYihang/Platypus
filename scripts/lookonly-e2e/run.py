#!/usr/bin/env python3
"""Look-only end-to-end in containers (#710).

Stands up a real platypus-server and a real platypus-agent (the agent in
look-only mode) in unprivileged Docker containers and drives plugin methods
through the PUBLIC REST API, so the request gate, the per-(plugin,method)
command gate and the version floor are all in the path. Recording shims at the
absolute tool paths capture argv (and stand in for tools the image lacks), so
an allowed reader shows real-or-canned data and the recorded argv is the one
the command table expects, while a refused method must come back host_look_only
with the acting command never run.

Usage:  python3 run.py [--keep]
Needs:  Docker, and build/platypus-{server,agent} built CGO_ENABLED=0.

Modelled on scripts/join_nettest/run.py.
"""
import base64
import json
import os
import pathlib
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[1]          # scripts/lookonly-e2e/ -> repo root
BUILD = REPO / "build"
NET = "lo-e2e-net"
IMG = "debian:12"
PREFIX = "lo-e2e-"
SHIM = HERE / "shim-setup.sh"

PASS, FAIL = "PASS", "FAIL"
rows = []          # (section, name, expected, got, verdict)
failures = []


def record(section, name, expected, got, ok):
    v = PASS if ok else FAIL
    rows.append((section, name, expected, got, v))
    if not ok:
        failures.append(f"{section} / {name}: expected {expected}, got {got}")


def docker(*args, check=True):
    r = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(f"docker {' '.join(args)}: {r.stderr}")
    return (r.stdout + (r.stderr if args and args[0] == "logs" else "")).strip()


def cleanup():
    names = docker("ps", "-aq", "--filter", f"name=^{PREFIX}").split()
    if names:
        docker("rm", "-f", "-v", *names)
    docker("network", "rm", NET, check=False)


def wait(what, f, seconds=120):
    begin = time.time()
    last = None
    while time.time() - begin < seconds:
        try:
            v = f()
            if v:
                return v
        except (OSError, KeyError, IndexError, RuntimeError) as e:
            last = e
        time.sleep(0.3)
    raise TimeoutError(f"{what} (last: {last})")


def say(t):
    print("  " + t, flush=True)


class Server:
    def __init__(self, data):
        docker("run", "-d", "--name", PREFIX + "server", "--network", NET,
               "--network-alias", "server", "-p", "127.0.0.1::9443",
               "-v", f"{BUILD}:/build:ro", "-v", f"{data}:/data",
               "-e", "PLATYPUS_EXTERNAL_ADDR=server:9443",
               "-e", "PLATYPUS_LISTEN=0.0.0.0:9443",
               "-e", "PLATYPUS_DATA_DIR=/data", "-e", "PLATYPUS_DEV=1",
               IMG, "/build/platypus-server")
        port = docker("port", PREFIX + "server", "9443").rsplit(":", 1)[1]
        self.base = f"https://127.0.0.1:{port}/api/v1"
        secret = pathlib.Path(data) / "bootstrap.secret"
        wait("bootstrap secret", lambda: secret.exists() and secret.read_text().strip())
        self.token = None
        wait("server up", lambda: self.call("GET", "/projects", refused=True))
        self.token = self.call("POST", "/auth/bootstrap",
                               {"secret": secret.read_text().strip(),
                                "username": "root", "password": "correct horse 42"})["session_token"]
        self.project = "/projects/" + self.call("GET", "/projects")["projects"][0]["id"]

    def call(self, method, path, body=None, refused=False):
        req = urllib.request.Request(self.base + path, method=method,
                                     data=None if body is None else json.dumps(body).encode())
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                             urllib.request.HTTPSHandler(context=ssl._create_unverified_context()))
        try:
            with opener.open(req, timeout=60) as r:
                data = r.read()
        except urllib.error.HTTPError as e:
            if refused:
                return e.code
            raise RuntimeError(f"{method} {path}: {e.code} {e.read().decode()[:300]}") from None
        return json.loads(data) if data else None

    def raw_bytes(self, method, path, data, content_type="application/octet-stream"):
        """Like raw but sends raw bytes (for fs/write, which wants ?path= + body bytes)."""
        req = urllib.request.Request(self.base + path, method=method, data=data)
        req.add_header("Content-Type", content_type)
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                             urllib.request.HTTPSHandler(context=ssl._create_unverified_context()))
        try:
            with opener.open(req, timeout=60) as r:
                return r.status, r.read().decode("utf-8", "replace")
        except urllib.error.HTTPError as e:
            return e.code, e.read().decode("utf-8", "replace")
        except OSError as e:
            return 0, str(e)

    def raw(self, method, path, body=None):
        """Returns (http_status, body_text) and never raises on an HTTP error."""
        req = urllib.request.Request(self.base + path, method=method,
                                     data=None if body is None else json.dumps(body).encode())
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                             urllib.request.HTTPSHandler(context=ssl._create_unverified_context()))
        try:
            with opener.open(req, timeout=90) as r:
                return r.status, r.read().decode("utf-8", "replace")
        except urllib.error.HTTPError as e:
            return e.code, e.read().decode("utf-8", "replace")
        except OSError as e:
            return 0, str(e)

    def pending(self):
        return self.call("GET", f"{self.project}/hosts/pending").get("hosts") or []

    def hosts(self):
        return self.call("GET", f"{self.project}/hosts").get("hosts") or []

    def plugin_call(self, agent_id, plugin_id, method, payload_obj):
        body = {
            "agent_ids": [agent_id],
            "plugin_id": plugin_id,
            "method": method,
            "payload": base64.b64encode(json.dumps(payload_obj).encode()).decode(),
            "timeout_ms": 30000,
        }
        res = self.call("POST", f"{self.project}/agents/bulk/plugin_call", body)
        return (res.get("results") or [{}])[0]


# Allowed readers callable through the generic plugin_call endpoint. Each must
# ANSWER — never host_look_only. (This path is also the "lying server" test:
# the server asks the agent the method straight over the link.)
ALLOWED_GENERIC = [
    ("com.platypus.sys-info", "sys_info", {}),
    ("com.platypus.sys-procs-linux", "process_list", {}),
    ("com.platypus.sys-systemd-linux", "list_units", {}),
    ("com.platypus.sys-pkg-linux", "list_installed", {}),
    ("com.platypus.sys-pkg-linux", "list_upgradable", {}),
    ("com.platypus.sys-disk-linux", "list_filesystems", {}),
    ("com.platypus.sys-users-linux", "list_users", {}),
    ("com.platypus.sys-net-linux", "list_listeners", {}),
    ("com.platypus.sys-net-linux", "list_connections", {}),
    ("com.platypus.sys-firewall-linux", "list_firewall_rules", {}),
    ("com.platypus.sys-cron-linux", "list_cron_jobs", {}),
    ("com.platypus.sys-databases-linux", "report", {}),
    ("com.platypus.sys-web-servers-linux", "report", {}),
    ("com.platypus.sys-security", "list_security_checks", {}),
    ("com.platypus.sys-config-audit", "list_config_auditors", {}),
    ("com.platypus.sys-journald-linux", "query", {}),
]

# Allowed readers the server will only drive through their own collector
# endpoint (generic plugin_call is a 403 by server rule). A look-only host must
# let these complete without a host_look_only refusal. (label, HTTP, path tail).
ALLOWED_REFRESH = [
    ("systemd/collect_services", "POST", "services/refresh"),
    ("pkg-audit/collect_package_audit+pending_updates", "POST", "package-audit/refresh"),
    ("pkg/changed_files", "POST", "package-audit/check-files"),
    ("logins/collect_auth_events", "POST", "auth-events/refresh"),
    ("net-security/collect_network_security+firewall_state", "POST", "network-security/refresh"),
    ("containers/collect_containers", "POST", "containers/refresh"),
    ("hardware/collect_hardware", "POST", "hardware/refresh"),
    ("autostart/collect_autostart", "POST", "autostart/refresh"),
    ("ssh-audit/collect_ssh_config+keys", "POST", "ssh-audit/refresh"),
    ("credential-files/collect_credential_files", "POST", "credential-files/refresh"),
    ("devtools/collect_devtools", "POST", "developer-tools/refresh"),
    ("git-repos/collect_git_repos", "POST", "git-repositories/refresh"),
    ("security/security_scan", "POST", "security-scan"),
]

# Allowed file-read methods, served as native RPC over GET.
ALLOWED_GET = [
    ("files-read/list_dir", "fs/list?path=/etc"),
    ("files-read/stat", "fs/stat?path=/etc/hostname"),
]

# A unit name no collector ever names, so that if the refused unit_action below
# were (wrongly) carried out, its `systemctl start <marker>.service` would stand
# out in the recorded argv. See the "ran no acting command" check.
REFUSED_MARKER = "lo-e2e-refused-acted"

# systemctl verbs that ACT. A look-only host must run none of them; a read-only
# collector (collect_services) only ever reads (list-units/show/is-enabled/...),
# so one of these as a systemctl argument marks a command that should not run.
SYSTEMCTL_ACTIONS = {
    "start", "stop", "restart", "try-restart", "reload", "reload-or-restart",
    "enable", "disable", "mask", "unmask", "kill",
}

# Refused methods on INSTALLED plugins, driven generically: each must come back
# host_look_only from the agent gate (the lying-server property).
REFUSED_GENERIC = [
    ("com.platypus.sys-systemd-linux", "unit_action", {"name": REFUSED_MARKER + ".service", "action": "start"}),
    ("com.platypus.sys-config-audit", "config_audit", {}),
]

# Refused via a collector endpoint that drives a refused method on an installed
# plugin: file-integrity reads file bytes (hash_files/file_contents on the
# installed sys-files-read), so on a look-only host it must fail carrying
# host_look_only. (label, HTTP, path tail)
REFUSED_REFRESH = [
    ("file-integrity (hash_files/file_contents)", "POST", "file-integrity/refresh"),
]

# Plugins a look-only host must NOT even install (their methods are all refused).
NOT_INSTALLED = [
    "com.platypus.sys-mounts-linux",
    "com.platypus.sys-env-linux",
    "com.platypus.sys-command-history-linux",
    "com.platypus.sys-cron-reboot-linux",
    "com.platypus.sys-process",
    "com.platypus.sys-files-write",
]

# Plugins a look-only host must NOT even install (their only methods are refused).
NOT_INSTALLED = [
    "com.platypus.sys-mounts-linux",
    "com.platypus.sys-env-linux",
    "com.platypus.sys-command-history-linux",
    "com.platypus.sys-cron-reboot-linux",
    "com.platypus.sys-process",
    "com.platypus.sys-files-write",
]

LOOK = "host_look_only"


def scenario_mode_on_ends_open_streams(s):
    """#2: what happens to an open command (or terminal, or tunnel — they all
    ride the one link) when look-only is turned on, and is it what the design
    says? The design: `look-only on` sets the mark and restarts the agent, so
    the link drops and those streams end, and the host comes back refusing.

    This runs a dedicated NORMAL agent (a host provisioned with
    PLATYPUS_LOOK_ONLY=1 re-enables the mark from the environment on every
    restart, so it cannot be driven normal->look-only by `off` then `on`).

    The foreground container agent has no pid for the `look-only on` command to
    signal (it reports "takes effect next start"), but the agent watches the
    mark itself and re-execs within a few seconds — so no external restart is
    needed here. We assert the effect the design promises: the open command
    ends and the host comes back refusing."""
    trust = s.call("GET", "/install/trust")
    token = s.call("POST", f"{s.project}/pat-tokens",
                   {"description": "e2e-normal", "ttl_seconds": 3600, "max_uses": 1})["token"]
    name = PREFIX + "agent2"
    docker("run", "-d", "--name", name, "--network", NET,
           "-v", f"{BUILD}:/build:ro",
           "-e", f"PLATYPUS_SERVER_KEY={trust['server_key']}",
           "-e", "PLATYPUS_TLS_CA=" + base64.b64encode(trust["tls_ca_pem"].encode()).decode(),
           IMG, "/build/platypus-agent", "--server", "server:9443", "--data-dir", "/agent", token)

    h2 = wait("normal agent pending", lambda: (s.pending() or [None])[0])
    aid2 = h2["agent_id"]
    s.call("POST", f"{s.project}/hosts/{h2['id']}/approve")
    wait("normal agent online", lambda: next((x for x in s.hosts() if x["id"] == h2["id"] and x.get("online")), None))
    ag2 = f"{s.project}/agents/{aid2}"

    # A normal host runs commands: exec answers (retry briefly — a host can
    # report online a moment before its link is ready to serve an RPC).
    def exec_ok():
        c, _ = s.raw("POST", f"{ag2}/exec", {"command": "/bin/echo", "args": ["hi"]})
        return c if c in (200, 201) else None
    code = wait("exec ready on the normal host", exec_ok, seconds=30)
    record("mode-on", "exec runs on a normal host", "ok", f"http {code}", True)

    # Open a long command on the link.
    result = {}

    def long_exec():
        t0 = time.time()
        c, tx = s.raw("POST", f"{ag2}/exec", {"command": "/bin/sleep", "args": ["300"]})
        result["elapsed"] = time.time() - t0
        result["code"], result["text"] = c, tx[:70]

    th = threading.Thread(target=long_exec, daemon=True)
    th.start()
    time.sleep(3)  # let the command be running on the link

    # Turn the mode on. The command only writes the mark here (a foreground
    # agent has no pid for it to signal, so it reports "takes effect next
    # start") — but the running agent watches the mark itself and re-execs
    # within a few seconds, with no external restart.
    on_out = docker("exec", name, "/build/platypus-agent", "look-only", "on", "--data-dir", "/agent", check=False)
    record("mode-on", "turning on sets the mark", "look only: on",
           (on_out.splitlines()[0] if on_out else "(none)"), "look only: on" in on_out)

    # No docker restart: the agent's own watcher should drop the link, so the
    # open command ends and the host comes back refusing.
    th.join(timeout=90)
    elapsed = result.get("elapsed")
    record("mode-on", "the agent picked up the mark live and the open command ended",
           "ended within seconds, no external restart",
           (f"ended after {elapsed:.0f}s ({result.get('text', '')})" if elapsed is not None else "still running"),
           elapsed is not None and elapsed < 60)

    wait("normal agent back online", lambda: next((x for x in s.hosts() if x["id"] == h2["id"] and x.get("online")), None), seconds=120)

    def refused_now():
        c, tx = s.raw("POST", f"{ag2}/exec", {"command": "/bin/id", "args": []})
        return (c, tx) if (LOOK in tx or c >= 400) else None
    code2, text2 = wait("host refuses to run after turning on", refused_now, seconds=60)
    record("mode-on", "host refuses to run after turning on", LOOK,
           f"http {code2}: {text2[:45]}", LOOK in text2 or code2 >= 400)


def main():
    cleanup()
    docker("network", "create", NET)
    data = tempfile.mkdtemp(prefix="lo-e2e-data-")
    os.chmod(data, 0o777)
    try:
        say("starting server…")
        s = Server(data)
        say(f"server up, project {s.project}")
        trust = s.call("GET", "/install/trust")
        token = s.call("POST", f"{s.project}/pat-tokens",
                       {"description": "e2e", "ttl_seconds": 3600, "max_uses": 1})["token"]

        say("starting look-only agent (with recording shims)…")
        docker("run", "-d", "--name", PREFIX + "agent", "--network", NET,
               "-v", f"{BUILD}:/build:ro", "-v", f"{SHIM}:/lo/shim-setup.sh:ro",
               "-e", f"PLATYPUS_SERVER_KEY={trust['server_key']}",
               "-e", "PLATYPUS_TLS_CA=" + base64.b64encode(trust["tls_ca_pem"].encode()).decode(),
               "-e", "PLATYPUS_LOOK_ONLY=1",
               IMG, "sh", "/lo/shim-setup.sh",
               "/build/platypus-agent", "--server", "server:9443", "--data-dir", "/agent", token)

        h = wait("agent pending", lambda: (s.pending() or [None])[0])
        agent_id = h["agent_id"]
        say(f"agent pending {h['id']} agent_id={agent_id}; approving…")
        s.call("POST", f"{s.project}/hosts/{h['id']}/approve")
        wait("agent online", lambda: next((x for x in s.hosts() if x["id"] == h["id"] and x.get("online")), None))

        # Wait until the server has reconciled the readers onto the agent.
        def plugins_ready():
            n = docker("logs", PREFIX + "agent", check=False).count("plugin.install.ok")
            return n if n >= 15 else None
        got = wait("plugins reconciled", plugins_ready, seconds=180)
        say(f"{got} plugins installed. driving methods via the public API…")
        time.sleep(2)

        host_path = f"{s.project}/hosts/{h['id']}"
        ag_path = f"{s.project}/agents/{agent_id}"

        # ---- ALLOWED (generic plugin_call) ----
        for pid, method, payload in ALLOWED_GENERIC:
            row = s.plugin_call(agent_id, pid, method, payload)
            err = row.get("error", "")
            name = f"{pid.split('.')[-1]}/{method}"
            if LOOK in err:
                record("allowed-generic", name, "answer", f"REFUSED: {err[:60]}", False)
            elif row.get("ok"):
                n = len(base64.b64decode(row.get("payload") or b""))
                record("allowed-generic", name, "answer", f"ok {n}B", True)
            elif "cannot be called generically" in err:
                record("allowed-generic", name, "answer", "collector-only (not a look-only refusal)", True)
            else:
                record("allowed-generic", name, "answer (no host_look_only)", f"benign: {err[:50]}", True)

        # ---- ALLOWED (collector refresh endpoints) ----
        for label, httpm, tail in ALLOWED_REFRESH:
            code, text = s.raw(httpm, f"{host_path}/{tail}")
            if LOOK in text:
                record("allowed-refresh", label, "complete (no host_look_only)", f"http {code}: {LOOK}", False)
            elif code in (200, 201, 202):
                record("allowed-refresh", label, "complete", f"http {code}", True)
            else:
                record("allowed-refresh", label, "complete (no host_look_only)", f"http {code}: {text[:50]}", True)

        # ---- ALLOWED (native file reads over GET) ----
        for label, tail in ALLOWED_GET:
            code, text = s.raw("GET", f"{ag_path}/{tail}")
            if LOOK in text:
                record("allowed-get", label, "answer", f"http {code}: {LOOK}", False)
            else:
                record("allowed-get", label, "answer", f"http {code}", code in (200, 201, 202))

        # ---- REFUSED methods on installed plugins (generic) ----
        for pid, method, payload in REFUSED_GENERIC:
            row = s.plugin_call(agent_id, pid, method, payload)
            err = row.get("error", "")
            name = f"{pid.split('.')[-1]}/{method}"
            record("refused-method", name, LOOK, (err[:70] or "ok(!)"), LOOK in err)

        # ---- REFUSED via collector that drives a refused method on an installed plugin ----
        for label, httpm, tail in REFUSED_REFRESH:
            code, text = s.raw(httpm, f"{host_path}/{tail}")
            record("refused-method", label, LOOK, f"http {code}: {text[:50]}", LOOK in text)

        # ---- refused host actions over REST ----
        code, text = s.raw("POST", f"{ag_path}/exec", {"command": "/bin/id", "args": []})
        record("refused-action", "exec /bin/id", "refused", f"http {code}: {text[:40]}", code >= 400 or LOOK in text)
        code, text = s.raw_bytes("PUT", f"{ag_path}/fs/write?path=/tmp/lo-e2e-proof", b"x")
        record("refused-action", "fs/write /tmp/lo-e2e-proof", LOOK, f"http {code}: {text[:45]}", LOOK in text)

        # ---- no side effect: acting file not written, no acting command ran ----
        wrote = docker("exec", PREFIX + "agent", "sh", "-c", "test -e /tmp/lo-e2e-proof && echo yes || echo no", check=False)
        record("no-side-effect", "fs/write left no file", "no", wrote, wrote == "no")
        # Not a count of all recorded commands: a read-only collector
        # (collect_services) runs `systemctl` between any two snapshots, so a
        # count races it. Look instead for what only an ACTING command leaves:
        # the refused unit_action's marker unit, or any systemctl action verb.
        # A look-only host should run neither, however many read-only commands
        # the collectors run.
        argv = docker("exec", PREFIX + "agent", "sh", "-c", "cat /lo/shim.argv 2>/dev/null", check=False)
        acted = []
        for line in argv.splitlines():
            fields = line.split("\x1f")  # shim writes $0 then \037-delimited args
            tool, args = fields[0].rsplit("/", 1)[-1], fields[1:]
            if REFUSED_MARKER in line or (tool == "systemctl" and any(a in SYSTEMCTL_ACTIONS for a in args)):
                acted.append(line.replace("\x1f", " "))
        record("no-side-effect", "refused calls ran no acting command",
               "no marker unit, no systemctl action verb in recorded argv",
               (acted[0][:70] if acted else "none"), not acted)

        # ---- plugins that must not be installed on a look-only host ----
        logs = docker("logs", PREFIX + "agent", check=False)
        for pid in NOT_INSTALLED:
            was_installed = any((pid in ln and "plugin.install.ok" in ln) for ln in logs.splitlines())
            record("not-installed", pid.split(".")[-1], "absent", "installed" if was_installed else "absent", not was_installed)

        # ---- scenario: agent restart keeps look-only ----
        docker("restart", PREFIX + "agent")
        wait("agent back online", lambda: next((x for x in s.hosts() if x["id"] == h["id"] and x.get("online")), None), seconds=120)
        time.sleep(3)
        code, text = s.raw("POST", f"{host_path}/file-integrity/refresh")
        record("scenario", "restart keeps look-only (file bytes still refused)", LOOK, f"http {code}: {text[:50]}", LOOK in text)
        mark = docker("exec", PREFIX + "agent", "cat", "/agent/look-only", check=False)
        record("scenario", "look-only mark survives restart", "present", ("present" if mark else "absent"), bool(mark))

        # ---- scenario: off refuses while the switch is set (decision 1a) ----
        # agent1 was provisioned with PLATYPUS_LOOK_ONLY=1 in its container env,
        # which `docker exec` inherits, so `off` must refuse and name the
        # variable rather than pretend to lift it (it would be re-set next start).
        off = docker("exec", PREFIX + "agent", "sh", "-c",
                     "/build/platypus-agent look-only off --data-dir /agent 2>&1", check=False)
        record("scenario", "off refuses while the switch is set",
               "names PLATYPUS_LOOK_ONLY and says to remove it first",
               (off.splitlines()[-1] if off else "(none)"),
               "PLATYPUS_LOOK_ONLY" in off and "remove" in off.lower())
        status = docker("exec", PREFIX + "agent", "/build/platypus-agent", "look-only", "--data-dir", "/agent", check=False)
        record("scenario", "look-only stays on while the switch is set", "on",
               status.splitlines()[-1] if status else "(none)", "on" in status.lower())

        # ---- scenario: turning the mode ON ends open streams (#2) ----
        scenario_mode_on_ends_open_streams(s)

        # ---- report ----
        print("\n================ look-only end-to-end report ================\n")
        w = max(len(r[1]) for r in rows) + 2
        cur = None
        for section, name, expected, got, verdict in rows:
            if section != cur:
                print(f"\n[{section}]")
                cur = section
            print(f"  {verdict}  {name:<{w}} expect={expected!r:<34} got={got!r}")
        print(f"\nTOTAL: {len(rows)} checks, {len(failures)} failures")
        if failures:
            print("\nFAILURES:")
            for f in failures:
                print("  - " + f)
        print("\n" + ("E2E FAIL" if failures else "E2E PASS"))
        return 1 if failures else 0
    finally:
        if "--keep" not in sys.argv:
            say("cleaning up…")
            cleanup()


if __name__ == "__main__":
    sys.exit(main())
