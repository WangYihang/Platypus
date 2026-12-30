#!/bin/sh
# Self-contained install end-to-end for macOS and Linux. It stands up a trial
# server on this host, runs the REAL install one-liner the server hands out, and
# checks the whole install path end to end:
#   - look-only install: download over TLS + sha256 + the agent's --help look-only
#     check + detach + enroll; the server then shows the host online and look-only;
#   - a wrong server address installs nothing ("Nothing was run.");
#   - teardown removes the agent (and the Linux @reboot job) and NEVER ~/.platypus/keys.
# Deep read-vs-refuse enforcement is covered by scripts/lookonly-e2e (run.py) and
# the Go suites; this script owns the install + teardown path those do not exercise.
#
# Runs on the system it stands on. Needs: python3 (for the server's REST API),
# curl, and — to build the artifacts if they are missing — go + goreleaser.
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
OUTDIR=${OUTDIR:-"$REPO/build/install-e2e"}
PORT=${PORT:-19443}
CHANNEL=${RELEASES_CHANNEL:-stable}
OS=$(go env GOOS 2>/dev/null || uname | tr 'A-Z' 'a-z')
ARCH=$(go env GOARCH 2>/dev/null || true)
[ -n "${ARCH:-}" ] || ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
SRV="$OUTDIR/platypus-server"
fail() { echo "install-e2e FAIL: $*" >&2; exit 1; }
ok()   { echo "  ok: $*"; }

# Keys sentinel: proves teardown never touches ~/.platypus/keys.
SENTINEL_MADE=no
sentinel_set() {
  if [ ! -e "$HOME/.platypus/keys" ]; then
    mkdir -p "$HOME/.platypus/keys" && printf 'KEEP\n' > "$HOME/.platypus/keys/.install-e2e-sentinel" && SENTINEL_MADE=yes
  fi
}
sentinel_check() {
  [ "$SENTINEL_MADE" = yes ] || return 0
  [ -f "$HOME/.platypus/keys/.install-e2e-sentinel" ] || fail "teardown deleted ~/.platypus/keys (sentinel gone)"
  rm -f "$HOME/.platypus/keys/.install-e2e-sentinel"
  rmdir "$HOME/.platypus/keys" 2>/dev/null || true
  rmdir "$HOME/.platypus" 2>/dev/null || true
}

[ -x "$SRV" ] || { echo "building artifacts (first run)..."; OUTDIR="$OUTDIR" sh "$HERE/build-artifacts.sh"; }

DATA="$OUTDIR/data"
rm -f "$DATA/platypus.db" "$DATA/bootstrap.secret" 2>/dev/null || true
PLATYPUS_DEV=1 PLATYPUS_DATA_DIR="$DATA" PLATYPUS_LISTEN="0.0.0.0:$PORT" PLATYPUS_EXTERNAL_ADDR="127.0.0.1:$PORT" \
  "$SRV" >"$OUTDIR/server.log" 2>&1 &
SPID=$!
cleanup() { kill "$SPID" 2>/dev/null || true; }
trap 'cleanup' EXIT INT TERM

# Wait for the server to write the bootstrap secret.
i=0; while [ $i -lt 60 ]; do [ -f "$DATA/bootstrap.secret" ] && break; kill -0 "$SPID" 2>/dev/null || fail "server exited; see $OUTDIR/server.log"; sleep 0.5; i=$((i+1)); done
[ -f "$DATA/bootstrap.secret" ] || fail "no bootstrap secret after 30s"

# Bootstrap + issue the real install command for this host, via the REST API.
CMD_FILE="$OUTDIR/install_cmd.sh"
BAD_FILE="$OUTDIR/install_cmd_bad.sh"
OS="$OS" ARCH="$ARCH" PORT="$PORT" DATA="$DATA" CMD_FILE="$CMD_FILE" BAD_FILE="$BAD_FILE" python3 - <<'PY' || fail "server API step failed"
import json,ssl,os,urllib.request,pathlib
port=os.environ["PORT"]; BASE="https://127.0.0.1:%s/api/v1"%port
ctx=ssl._create_unverified_context()
def call(m,p,b=None,tok=None):
    r=urllib.request.Request(BASE+p,method=m,data=None if b is None else json.dumps(b).encode())
    r.add_header("Content-Type","application/json")
    if tok: r.add_header("Authorization","Bearer "+tok)
    o=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPSHandler(context=ctx))
    try:
        with o.open(r,timeout=30) as x: return x.status,x.read().decode()
    except urllib.error.HTTPError as e: return e.code,e.read().decode()
sec=pathlib.Path(os.environ["DATA"],"bootstrap.secret").read_text().strip()
st,b=call("POST","/auth/bootstrap",{"secret":sec,"username":"root","password":"install e2e 42"})
assert st==200,(st,b); tok=json.loads(b)["session_token"]
pid=json.loads(call("GET","/projects",tok=tok)[1])["projects"][0]["id"]
st,b=call("POST","/projects/%s/install-artifacts"%pid,{"target_os":os.environ["OS"],"target_arch":os.environ["ARCH"],"ttl_seconds":3600,"max_uses":9,"server_endpoint":"127.0.0.1:%s"%port,"auto_approve":True},tok=tok)
assert st==201,(st,b); d=json.loads(b)
key="curl" if os.environ["OS"]!="windows" else "powershell"
pathlib.Path(os.environ["CMD_FILE"]).write_text(d["install_commands_strict"][key]+"\n")
# A copy pointed at a wrong port -> must install nothing.
pathlib.Path(os.environ["BAD_FILE"]).write_text(d["install_commands_strict"][key].replace("127.0.0.1:%s"%port,"127.0.0.1:1")+"\n")
pathlib.Path(os.environ["DATA"],"e2e-state.json").write_text(json.dumps({"tok":tok,"pid":pid}))
print("issued install command for %s/%s"%(os.environ["OS"],os.environ["ARCH"]))
PY

sentinel_set

# Case 1: wrong address installs nothing.
echo "case: wrong address installs nothing"
if PLATYPUS_LOOK_ONLY=1 sh "$BAD_FILE" >/dev/null 2>&1; then :; fi
[ -d "$HOME/.platypus/agent" ] && fail "a wrong address left an agent behind" || ok "nothing installed for a wrong address"

# Case 2: look-only install succeeds and the host comes online look-only.
echo "case: look-only install"
PLATYPUS_LOOK_ONLY=1 sh "$CMD_FILE" >"$OUTDIR/install.out" 2>&1 || fail "install command returned non-zero: $(cat "$OUTDIR/install.out")"
grep -qi "detached" "$OUTDIR/install.out" || echo "  note: install.out: $(cat "$OUTDIR/install.out")"
ONLINE=$(PORT="$PORT" DATA="$DATA" python3 - <<'PY'
import json,ssl,os,time,urllib.request,pathlib
port=os.environ["PORT"]; BASE="https://127.0.0.1:%s/api/v1"%port
ctx=ssl._create_unverified_context()
S=json.loads(pathlib.Path(os.environ["DATA"],"e2e-state.json").read_text()); tok=S["tok"]; pid=S["pid"]
def call(p):
    r=urllib.request.Request(BASE+p,headers={"Authorization":"Bearer "+tok})
    o=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPSHandler(context=ctx))
    with o.open(r,timeout=20) as x: return json.loads(x.read())
for _ in range(30):
    hs=call("/projects/%s/hosts"%pid).get("hosts",[])
    for h in hs:
        if h.get("online") and h.get("look_only"): print("yes"); raise SystemExit
    time.sleep(1)
print("no")
PY
)
[ "$ONLINE" = yes ] || fail "host did not come online look-only (see $OUTDIR/server.log)"
ok "host online and look_only=true"

# Case 3: teardown removes everything but keys.
echo "case: teardown"
sh "$HERE/teardown-posix.sh" "$DATA" "$PORT"
[ -d "$HOME/.platypus/agent" ] && fail "teardown left the agent behind" || ok "agent removed"
[ -f /etc/cron.d/platypus-agent ] && fail "teardown left the @reboot job" || ok "no @reboot job left"
sentinel_check && ok "~/.platypus/keys preserved"

cleanup; trap - EXIT INT TERM
echo "install-e2e PASS ($OS/$ARCH)"
