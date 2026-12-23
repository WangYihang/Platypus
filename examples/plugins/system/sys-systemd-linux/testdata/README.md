# Recorded outputs

Recorded in December 2026 in emulated virtual machines (QEMU), with the
command and environment that the plugin uses. Nothing here is made up.

- `systemctl_show.txt`: Ubuntu 24.04, systemd 255. Shortened: the units below
  and two of the system, unchanged and in the order of the answer.
- `rc_status.txt`: Alpine 3.22.8, OpenRC 0.62.6, complete.

What the units did, some 35 seconds before the recording:

| Unit | |
|---|---|
| `backup-ok`, `backup-db` | jobs of timers, `exit 0` and `exit 1` |
| `never.timer` | has not started its job yet |
| `signal`, `timeout`, `oom` | killed by SIGSEGV, after `TimeoutStartSec=2`, and over `MemoryMax=20M` |
| `pre` | `ExecStartPre=/bin/false` |
| `fast-loop` | `exit 3` with `Restart=on-failure`, stopped by the start limit |
| `slow-loop` | `exit 4` with `Restart=always`, `RestartSec=5` |
| `runs`, `busy` | a service and a job that run |
| `nosuch` | does not exist, another unit wants it |

In OpenRC, `good`, `loop` and `gaveup` are supervised: the first runs, the
second ends every 3 seconds, the third failed until its supervisor gave up.
`crash` was started and died, `nostart` did not start.
