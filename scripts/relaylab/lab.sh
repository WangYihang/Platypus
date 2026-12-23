#!/bin/bash
# The experiments of docs/design/mesh.md. Linux, root, with go, jq, iproute2.
#
#   export LAB=/some/empty/directory
#   ./lab.sh build        the programs, two versions of the agent among them
#   ./lab.sh up           a server, two relays and one host, each in a network
#                         of its own
#   ./lab.sh check        experiment 1: the host is enrolled and managed through
#                         a relay, by agents that know nothing of relays
#   ./lab.sh fleets       experiment 2: 100 hosts on a slow line
#   ./lab.sh down         stops all of it and removes the networks
#
#   server 10.1.0.1 --- 10.1.0.2 relay1 10.2.0.1 ---+
#                 \---- 10.1.0.3 relay2 10.2.0.2 ---+--- 10.2.0.10 host1
#
# The host has no route to 10.1.0.0/24 and cannot resolve the server's name.
set -euo pipefail
: "${LAB:?}"
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
NAME=platypus.test
ADMIN_PW=relaylab-Relaylab-1
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY NO_PROXY http_proxy https_proxy all_proxy no_proxy
in_ns() { ip netns exec "$1" "${@:2}"; }

build() {
  mkdir -p "$LAB/bin" "$LAB/keys"
  cd "$HERE/../.."
  openssl genpkey -algorithm ed25519 -out "$LAB/keys/priv.pem"
  local v pkg=github.com/WangYihang/Platypus pub
  pub=$(openssl pkey -in "$LAB/keys/priv.pem" -pubout -outform DER | tail -c 32 | base64 -w0)
  export CGO_ENABLED=0
  go build -o "$LAB/bin/" ./cmd/platypus-server ./scripts/relaylab
  for v in v0.1.0 v0.2.0; do
    go build -ldflags "-s -w -X $pkg/pkg/version.Version=$v -X $pkg/internal/agent.SigningPublicKey=$pub" -o "$LAB/bin/agent-$v" ./cmd/platypus-agent
  done
}

hosts_of() { # namespace, lines of its /etc/hosts
  mkdir -p "/etc/netns/$1/cron.d"
  printf '127.0.0.1 localhost\n%s' "$2" >"/etc/netns/$1/hosts"
  : >"/etc/netns/$1/resolv.conf"
  echo -n "$1" | md5sum | cut -c1-32 >"/etc/netns/$1/machine-id"
}

net() { # bridge, namespace, address
  ip link add "v$2$1" type veth peer name "$1" netns "$2"
  ip link set "v$2$1" master "$1" up
  in_ns "$2" ip addr add "$3/24" dev "$1"
  in_ns "$2" ip link set "$1" up
}

up() {
  mkdir -p "$LAB/data/releases" "$LAB/log" "$LAB/run"
  ip link add out type bridge && ip link set out up
  ip link add inn type bridge && ip link set inn up
  for n in srv rel1 rel2 host1; do
    ip netns add $n
    in_ns $n ip link set lo up
    in_ns $n sysctl -qw net.ipv4.ip_forward=0
  done
  hosts_of srv "10.1.0.1 $NAME"$'\n'
  hosts_of rel1 "10.1.0.1 $NAME"$'\n'
  hosts_of rel2 "10.1.0.1 $NAME"$'\n'
  hosts_of host1 ""
  net out srv 10.1.0.1
  net out rel1 10.1.0.2
  net out rel2 10.1.0.3
  net inn rel1 10.2.0.1
  net inn rel2 10.2.0.2
  net inn host1 10.2.0.10
  # A bridge that the filter of the machine sees would drop here.
  sysctl -qw net.bridge.bridge-nf-call-iptables=0 2>/dev/null || true
  release v0.1.0
  ip netns exec srv env -i PATH="$PATH" HOME="$LAB/run" \
    PLATYPUS_EXTERNAL_ADDR=$NAME:9443 PLATYPUS_LISTEN=0.0.0.0:9443 PLATYPUS_DATA_DIR="$LAB/data" \
    PLATYPUS_BOOTSTRAP_ADMIN_USERNAME=admin PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD=$ADMIN_PW PLATYPUS_BOOTSTRAP_PROJECT=default \
    "$LAB/bin/platypus-server" >"$LAB/log/server.log" 2>&1 &
  echo $! >"$LAB/run/server.pid"
  relay rel1
  relay rel2
  for _ in $(seq 100); do in_ns srv curl -ksf -o /dev/null https://$NAME:9443/ && return; sleep 0.2; done
  tail -5 "$LAB/log/server.log"; return 1
}

release() { # version: what the server offers from now on
  cat >"$LAB/run/artifacts.json" <<JSON
[{"path":"$LAB/bin/agent-$1","goos":"linux","goarch":"amd64","type":"Binary","extra":{"ID":"platypus-agent"}}]
JSON
  (cd "$HERE/../.." && go run ./scripts/stage_releases --dist "$LAB/run" --releases-dir "$LAB/data/releases" --version "$1" --channel stable --privkey "$LAB/keys/priv.pem")
}

relay() { # namespace, further flags
  ip netns exec "$1" "$LAB/bin/relaylab" relay -listen 10.2.0.${1#rel}:7420 -server $NAME:9443 "${@:2}" >>"$LAB/log/$1.log" 2>&1 &
  echo $! >"$LAB/run/$1.pid"
}

# The pid is that of the program: ip and env replace themselves by it.
stop() { kill "${2:--TERM}" "$(cat "$LAB/run/$1.pid")"; }

api() { # method, path, [body]
  [ -s "$LAB/run/token" ] || in_ns srv curl -ksf https://$NAME:9443/api/v1/auth/login -H 'Content-Type: application/json' \
    -d "{\"username\":\"admin\",\"password\":\"$ADMIN_PW\"}" | jq -r .session_token >"$LAB/run/token"
  in_ns srv curl -ks -X "$1" "https://$NAME:9443/api/v1$2" -H "Authorization: Bearer $(cat "$LAB/run/token")" \
    -H 'Content-Type: application/json' ${3:+-d "$3"}
}

install_link() {
  api POST /projects/default/install-artifacts "{\"server_endpoint\":\"$NAME:9443\",\"auto_approve\":true}" | jq -r .download_token
}

install() { # host, relay address: the install command, as on a real host
  local link ca="$LAB/run/ca.pem"
  link=$(install_link)
  api GET /install/trust | jq -r .tls_ca_pem >"$ca"
  mkdir -p "$LAB/run/$1"
  in_ns "$1" env -i PATH="$PATH" HOME="$LAB/run/$1" HTTPS_PROXY="http://$2" \
    sh -c "curl -fsS --cacert $ca https://$NAME:9443/api/v1/install/$link | sh" >"$LAB/log/$1.log" 2>&1
}

agent_of() { api GET /projects/default/hosts | jq -r ".hosts[] | select(.hostname != null) | .agent_id" | head -1; }

# 100 hosts beside a running lab, and between relay1 and the
# server a line of 20 Mbit/s, 40 ms there and back and 200 ms of queue.
fleet_up() { # loss in percent
  ip netns add fleet
  in_ns fleet ip link set lo up
  net inn fleet 10.2.0.100
  for i in $(seq 101 200); do in_ns fleet ip addr add 10.2.0.$i/24 dev inn; done
  # What the relays know of the addresses is of an earlier fleet.
  for r in rel1 rel2; do in_ns $r ip neigh flush dev inn; done
  in_ns rel2 ip route replace 10.9.0.1/32 via 10.1.0.1
  "$LAB/bin/relaylab" wire -loss "$1" &
  sleep 1
}

fleet_down() {
  for p in $(ip netns pids fleet); do kill "$p"; done
  pkill -f "$LAB/bin/relaylab wire" || true
  ip netns del fleet
}

fleet() { # name, port, flags of the relay (- for none), flags of the fleet
  local name=$1 port=$2 log=$LAB/log/$1.log r h
  ip netns exec rel1 "$LAB/bin/relaylab" relay -listen 10.2.0.1:$port -server 10.9.0.1:$port ${3#-none} >"$log.relay" 2>&1 &
  r=$!
  # The second relay has a line of its own, without loss.
  ip netns exec rel2 "$LAB/bin/relaylab" relay -listen 10.2.0.2:$port -server 10.9.0.1:$port >/dev/null 2>&1 &
  local r2=$!
  ip netns exec fleet "$LAB/bin/relaylab" hosts -server 10.9.0.1:$port -relays "10.2.0.1:$port${SECOND:+,10.2.0.2:$port}" 2>"$log.hosts" &
  h=$!
  ip netns exec srv "$LAB/bin/relaylab" fleet -listen 0.0.0.0:$port -name "$name" "${@:4}" 2>&1 | while read -r l; do
    if [ "$l" = STOP ]; then kill $r; else echo "$l"; fi
  done
  [ -d /proc/$r ] && awk -v n="$name" '/VmHWM/{m=$2/1024} END{printf "%s: relay %.0f MB at most", n, m}' /proc/$r/status &&
    awk '{printf ", %.1f s of CPU\n", ($14+$15)/100}' /proc/$r/stat
  kill $h $r2 $r 2>/dev/null || true
}

# --- experiment 1 ---

now() { date +%s.%N; }
since() { echo "$(now) - $1" | bc | sed 's/^\./0./' | cut -c1-5; }
online() { api GET /projects/default/hosts | jq -r '.hosts[0].online'; }
until_online() { # true | false, what to print
  local t; t=$(now)
  for _ in $(seq 600); do
    [ "$(online)" = "$1" ] && { echo "$2: $(since "$t") s"; return; }
    sleep 0.1
  done
  echo "FAILED: $2: not within a minute"; return 1
}
ok() { if [ "$2" = "$3" ]; then echo "ok      $1"; else echo "FAILED  $1: got $2, want $3"; fi; }

# start_agent runs the installed agent again, through a relay.
start_agent() {
  local home=$LAB/run/host1
  pkill -f "$home/.platypus/agent/bin/platypus-agent" || true
  sleep 1.2
  ip netns exec host1 env -i PATH="$PATH" HOME="$home" PLATYPUS_SERVER=$NAME:9443 HTTPS_PROXY="http://$1" \
    "$home/.platypus/agent/bin/platypus-agent" --detach >/dev/null 2>&1
}

terminal() { in_ns srv "$LAB/bin/relaylab" terminal -url "wss://$NAME:9443/api/v1$P/terminal/ws" -token "$(cat "$LAB/run/token")" "$@"; }

swap_relay2() { # flags: relay2 with these in place of the one that runs
  stop rel2; sleep 0.3; relay rel2 "$@"; sleep 0.3
}

check() {
  local home=$LAB/run/host1 log w ca=$LAB/run/ca.pem link token
  log=$home/.platypus/agent/agent.log
  ok "the host cannot reach the server" "$(in_ns host1 curl -ksS -m 3 https://10.1.0.1:9443/ 2>&1 | grep -c 'connect to')" 1
  install host1 10.2.0.1:7420
  until_online true "installed and online through relay1"
  P=/projects/default/agents/$(agent_of)
  sleep 4 # the server installs the plugins
  ok "a command runs" "$(api POST "$P/exec" '{"command":"echo","args":["SECRET-4711"]}' | jq -r .stdout)" SECRET-4711
  ok "a terminal opens" "$(terminal)" "terminal: a command ran"
  head -c 64000000 /dev/urandom >"$LAB/run/big"
  w=(-ksS -H "Authorization: Bearer $(cat "$LAB/run/token")")
  in_ns srv curl "${w[@]}" -o /dev/null -X PUT --data-binary "@$LAB/run/big" "https://$NAME:9443/api/v1$P/fs/write?path=$home/big"
  in_ns srv curl "${w[@]}" -o "$LAB/run/back" "https://$NAME:9443/api/v1$P/fs/read?path=$home/big"
  ok "64 MB there and back" "$(cmp "$LAB/run/big" "$LAB/run/back" && cmp "$LAB/run/big" "$home/big" && echo same)" same
  release v0.2.0 >/dev/null
  api POST "$P/upgrade" '{}' >/dev/null
  sleep 4
  ok "the agent upgraded itself" "$(api GET /projects/default/hosts | jq -r '.hosts[0].build_version')" v0.2.0
  ok "the relay leads nowhere else" "$(in_ns host1 curl -sS -m 3 -x http://10.2.0.1:7420 https://10.1.0.2:22/ 2>&1 | grep -o 403)" 403

  terminal -hold 15s & w=$!
  sleep 1.5; stop rel1
  until_online false "relay stopped, host offline after"
  sleep 3; relay rel1
  until_online true "relay started again, host online after"
  wait "$w"

  sleep 1; terminal -hold 55s & w=$!
  sleep 1.5; in_ns rel1 ip link set inn down; in_ns rel1 ip link set out down
  until_online false "relay without power, host offline after"
  wait "$w"
  in_ns rel1 ip link set inn up; in_ns rel1 ip link set out up

  swap_relay2 -hostile "record=$LAB/run/record"
  start_agent 10.2.0.2:7420
  until_online true "through a relay that records, online after"
  sleep 3; api POST "$P/exec" '{"command":"echo","args":["SECRET-4711"]}' >/dev/null
  link=$(install_link)
  token=$(in_ns host1 curl -fsS -x http://10.2.0.2:7420 --cacert "$ca" "https://$NAME:9443/api/v1/install/$link" | sed -n "s/^AGENT_TOKEN='\(.*\)'/\1/p")
  for w in SECRET-4711 "$link" "$token" "$(basename "$P")"; do
    ok "not in the record: ${w:0:11}" "$(grep -caF -- "$w" "$LAB/run/record")" 0
  done
  ok "in the record: the server's name" "$(grep -qaF $NAME "$LAB/run/record" && echo yes)" yes

  w=$(grep -c "bad record MAC" "$LAB/log/server.log" || true)
  swap_relay2 -hostile flip
  for _ in $(seq 20); do # the byte is some way into the connection
    api POST "$P/exec" '{"command":"env"}' >/dev/null
    [ "$(grep -c "bad record MAC" "$LAB/log/server.log")" -gt "$w" ] && break
    sleep 1
  done
  ok "a changed byte ends the link" "$([ "$(grep -c "bad record MAC" "$LAB/log/server.log")" -gt "$w" ] && echo yes)" yes

  cp -r "$LAB/data/releases" "$LAB/releases2"; mkdir -p "$LAB/data2"; mv "$LAB/releases2" "$LAB/data2/releases"
  ip netns exec rel2 env -i PATH="$PATH" HOME="$LAB/run" PLATYPUS_EXTERNAL_ADDR=$NAME:9444 PLATYPUS_LISTEN=127.0.0.1:9444 \
    PLATYPUS_METRICS_LISTEN=127.0.0.1:9466 PLATYPUS_DATA_DIR="$LAB/data2" "$LAB/bin/platypus-server" >"$LAB/log/server2.log" 2>&1 &
  sleep 3; swap_relay2 -hostile to=127.0.0.1:9444; sleep 6
  ok "an impostor of the server is refused" "$(tail -3 "$log" | grep -c -m1 "certificate signed by unknown authority")" 1
  ok "and the host stays offline" "$(online)" false
  swap_relay2
  until_online true "through an honest relay again, online after"
}

# --- experiment 2 ---

fleets() {
  local loss
  for loss in 0 1; do
    fleet_up $loss
    fleet "a connection each, loss $loss%" 96${loss}1 -none -phase 10s
    fleet "one link for all, loss $loss%" 96${loss}2 -one-link -phase 10s
    fleet_down; sleep 1
  done
  fleet_up 0
  SECOND=1 fleet "a connection each, relay stopped" 9621 -none -lose-relay
  SECOND=1 fleet "one link for all, relay stopped" 9622 -one-link -lose-relay
  fleet_down
}

down() {
  set +e
  for n in host1 rel1 rel2 srv; do
    for p in $(ip netns pids $n 2>/dev/null); do kill -9 "$p"; done
    ip netns del $n
    rm -rf "/etc/netns/$n"
  done
  ip link del out; ip link del inn
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then "$@"; fi
