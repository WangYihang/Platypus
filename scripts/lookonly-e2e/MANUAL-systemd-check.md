# Look-only on a real systemd host — a ten-minute check by hand

The automated end-to-end test (`scripts/lookonly-e2e/run.py`) runs the agent
look-only in an **unprivileged** container, so `systemctl` and `journalctl`
answer from recording stand-ins, not a booted system. This short check closes
that gap: run it once on an ordinary Linux host with systemd before the 2.13.0
release, to confirm the service and log readers come back with **real** data on
a look-only host and that nothing that acts is allowed. Use a throwaway test
machine, not one that matters.

You need: a Linux host with systemd (any recent Debian, Ubuntu, Fedora or
Rocky), and a Platypus server you can reach. About ten minutes.

1. **Install the agent look-only** (the mark is kept across restarts):

   ```
   sudo PLATYPUS_LOOK_ONLY=1 ./platypus-agent --server <server:port> <join-or-pat-token>
   ```

   The agent logs, once: `look-only: set from PLATYPUS_LOOK_ONLY on first start`
   and `look-only: this host answers what looks and refuses all that runs,
   writes, connects or installs`. Approve the host in the web UI.

2. **Confirm the mark is really set**, on the host:

   ```
   sudo ./platypus-agent look-only          # -> "look only: on since <time>"
   ```

3. **Look at the services** (web UI → the host → Services, or
   `POST /api/v1/projects/<pid>/hosts/<hid>/services/refresh`). Expect a real
   unit list — `ssh.service`, `systemd-journald.service`, `cron.service` and so
   on, with their active/enabled state. This is `systemctl list-units` /
   `systemctl show` passing the look-only command gate and returning real data.

4. **Look at the system log** (web UI → the host → Logs, or
   `POST .../logs` with a small `lines`). Expect real recent journal lines.
   This is `journalctl` passing the gate. Note, as the guide says, that the log
   body is whatever applications wrote and may contain secrets.

5. **Try something that acts, and watch it be refused.** In the web UI, open a
   service and try Start/Stop/Restart, or try to open a terminal, or edit a
   file. Each must fail with the look-only message
   (`host_look_only: this host is set to look only…`). On the host, nothing
   changes: `systemctl is-active <unit>` is the same before and after, and the
   agent log shows the refusal, not a `systemctl start`.

6. **Turn it off again**, on the host (only the host can):

   ```
   sudo ./platypus-agent look-only off      # restarts the agent; sessions and forwards end
   sudo ./platypus-agent look-only          # -> "look only: off"
   ```

What you should have seen: services and logs read with real data; every action
refused with `host_look_only`; the host unchanged; and the mark set and lifted
only from the host itself. If a reader is refused with `host_look_only` on a
real systemd host, that is a command-table gap — capture the agent log line
(it names the plugin, the method and the command) and report it.
