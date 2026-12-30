#!/bin/sh
# Remove the agent this install end-to-end put on THIS host. Never deletes
# ~/.platypus/keys; never removes an agent that points at another server.
# Args: [DATA_DIR] [PORT]   (used only to recognise this trial's server.)
set -u
PORT=${2:-19443}
AGENT="$HOME/.platypus/agent"

ours=no
if [ -d "$AGENT" ]; then
  srv=$(cat "$AGENT/server" "$AGENT/servers" 2>/dev/null)
  case "$srv" in *"127.0.0.1:$PORT"*) ours=yes ;; esac
fi
if [ "$ours" = yes ]; then
  : > "$AGENT/stopped" 2>/dev/null
  p=$(tr -dc 0-9 < "$AGENT/agent.lock" 2>/dev/null)
  if [ -n "$p" ]; then kill "$p" 2>/dev/null; sleep 1; kill -9 "$p" 2>/dev/null; fi
  pkill -f "$AGENT/bin/platypus-agent" 2>/dev/null
  rm -rf "$AGENT"
  # ~/.platypus only if now empty; keys (if any) keep it, and we leave it.
  rmdir "$HOME/.platypus" 2>/dev/null || true
elif [ -d "$AGENT" ]; then
  echo "teardown: $AGENT is not from this trial — left untouched" >&2
fi

# Linux only: the @reboot job a root look-only install writes.
CRON=/etc/cron.d/platypus-agent
if [ -f "$CRON" ] && grep -q platypus "$CRON" 2>/dev/null; then rm -f "$CRON" 2>/dev/null || true; fi
