# Who listens (#447) and hardware (#449)

Two Linux additions. The first makes the Network view say which process,
service and container is behind a port. The second is a new inventory kind,
built like autostart and containers ([design](autostart-containers.md)).

## #447: an extension of `sys-net-linux`, not a new plugin

`com.platypus.sys-net-linux` 1.1.0 adds the owner to the two lists it has,
and the Network view gets the columns. Reasons:

- A second plugin would read the same `/proc/net` files and list the same
  ports, and the user would see them in two views that can disagree.
- Host comparison (#473) and the Network view already call `list_listeners`.
- It works: every field is an addition, so an old plugin with the new server
  and a new plugin with an old agent both keep working.

**Live, not stored.** Ports and process IDs change by the minute. So there is
no inventory kind, no policy switch and no migration. Comparison goes on
storing the list it read on request, without owners.

### Sources and scopes

It reads files and runs no command.

| `fs.read` | For |
|---|---|
| `/proc/net/tcp`, `tcp6`, `udp`, `udp6` | the sockets (before: all of `/proc/net`) |
| `/pro?` | the names in `/proc`, not what is in them |
| `/proc/*/fd`, `/proc/*/fd/*` | which process has which socket; links are read, never opened |
| `/proc/*/status` | name, parent, user |
| `/proc/*/cmdline` | arguments |
| `/proc/*/exe` | path of the program; the link is read, never opened |
| `/proc/*/cgroup` | systemd unit and container ID |
| `/etc/passwd` | user names |

Not `/proc/*/environ`, and not `cwd`: it says little about a service.

### Listener

One per protocol, address and port: sockets that share a port
(`SO_REUSEPORT`) and processes that share a socket (nginx and its workers)
are one listener. The plugin answers in its present style (`localAddr`); the
server's operation returns:

| Field | |
|---|---|
| `protocol` | `tcp` or `udp` |
| `address`, `port` | address in its usual form (`::1`) |
| `family` | `ipv4` or `ipv6` |
| `exposure` | `loopback`, `any` (all addresses) or `address` (one that is not loopback) |
| `owners` | at most 5: `pid`, `ppid`, `name`, `user`, `exe`, `command`, `command_truncated`, `unit`, `container_id`, `container_name` |
| `user` | who made the socket; known even when no process was found |
| `processes` | how many processes have the socket; 0 when none was found |

`owners` has the processes whose parent does not have the socket too, so
nginx's master and not its workers. systemd (PID 1) is left out when another
process has the socket: it keeps the socket of an activated service.

The answer also has `owners_supported` (false with an old plugin),
`owners_limited` and `unreadable_processes`: an agent that is not root sees only its own
processes, and the view says so instead of showing "no owner".

A UDP socket counts as listening when it has no peer, as in `ss -lu`. That
includes the short-lived ones of clients. A port in the kernel's range for
clients (`ip_local_port_range`) that a process has is marked `client_port`.

**Unit** is the innermost `.service` or `.scope` in the cgroup path. **Container** is the
64-digit ID in it (Docker, Podman, containerd, CRI-O). The port of a
published Docker container belongs to `docker-proxy`; the server names the
container from the stored container inventory, by published port, for callers
with `inventory:read`. What a login session started has its scope,
`session-3.scope`, and is marked "Login session". That is information, not a
warning.

### Server and UI

- Operation `list_host_listeners`, `GET hosts/{hid}/listeners` and an MCP
  tool. It needs `rpc:invoke`, as reading ports does today; the tool is only
  offered with `--mcp-allow-actions`, as `read_host_lists` is.
- `command` is masked argument by argument under a `masked` policy, as in the
  Environment view. That is why the UI asks the server and no longer the
  plugin. Arguments are cut whole, so half a token cannot escape the mask.
  The live process list masks nothing today; this design does not change it.
- Network view: the Listeners table gets Process, User, Service and Exposure
  columns, filters, and links to Services and Containers. Connections get
  `pid` and the process' name, so filtering by process replaces a summary per
  process. macOS and Windows stay as they are.
- With the old plugin the new columns are left out and a line says that the
  plugin needs an update.
- Comparison lists TCP only, as before.

### Limits and what is not covered

100 000 processes, 10 000 descriptors a process, 50 000 in all, the lowest 256
of every process first, 5 owners a listener, 2 KiB of arguments, 20 s. What a
limit left out is said.

Not covered: sockets in other network namespaces (a container's own ports are
in Containers), ports that only the firewall forwards (Docker without
`userland-proxy`, Kubernetes NodePort), raw and Unix sockets, reverse DNS.

## #449: `com.platypus.sys-hardware-linux`, kind `hardware`

Collected on connect, on the schedule and on demand, with a policy switch.
It reads files and runs no command: `lspci`, `lsusb`, `lsblk` and `dmidecode`
read the same files.

### Stored or live

| Stored | Why |
|---|---|
| System, board, firmware, CPU, NUMA, memory modules, PCI, USB, disks | asset data, wanted while the host is offline |
| Kernel modules and their parameters | change rarely |
| Current boot, taint, crash dumps, memory errors, OOM kills, RAID and disk state | health as of the collection |

| Only live or taken from elsewhere | Why |
|---|---|
| Kernel errors | log lines are not copied to the server; read with `sys-journald-linux`, as in Logs. From 1.1.0 it returns the kernel's alone (`kernel: true`); before, the browser filters them |
| Past boots and shutdowns | the login timeline (#445) stores them already |
| Mounts, space, temperature, load | Disks and Mounts show them live, or they are metrics |

### Sources and scopes

All `fs.read`. A path under `/sys/bus` or `/sys/class` is a link into
`/sys/devices`, and the agent checks where it leads, hence the patterns.

| Scope | For |
|---|---|
| `/proc/cpuinfo`, `/proc/meminfo`, `/proc/modules`, `/proc/cmdline`, `/proc/stat`, `/proc/vmstat`, `/proc/sys/kernel/{osrelease,tainted}`, `/proc/sys/kernel/random/boot_id` | CPU, memory, modules, boot |
| `/sys/devices/system/cpu/vulnerabilities`, `/sys/devices/system/node/node*/{cpulist,meminfo}` | CPU weaknesses, NUMA |
| `/sys/devices/system/edac/mc/mc*/{ce_count,ue_count}` | memory errors |
| `/sys/devices/virtual/dmi/id/{sys_vendor,product_name,product_version,product_serial,product_uuid,board_*,bios_*,chassis_type,chassis_serial}` | system |
| `/sys/firmware/dmi/entries/17-*/raw` | memory modules (root only) |
| `/sys/firmware/devicetree/base/{model,serial-number}` | system on ARM |
| `/sys/hypervisor/type` | Xen |
| `/sys/bus/pci/devices`, `/sys/bus/usb/devices`, `/sys/class/block` and the links in them | names of the devices, and where they are |
| `/sys/devices/**/{vendor,device,class,subsystem_vendor,subsystem_device,driver}` | PCI |
| `/sys/devices/**/{idVendor,idProduct,manufacturer,product,serial,speed}` | USB, serial number of disks |
| `/sys/devices/**/{size,removable,ro,queue/rotational,model,state,vpd_pg80}`, `/sys/devices/virtual/block/*/{dm/name,md/level,md/degraded}` | disks, RAID |
| `/sys/module/*/parameters/*` | parameters |
| `/usr/share/hwdata/{pci,usb}.ids`, `/usr/share/misc/{pci,usb}.ids` | names; without them the numbers are shown |
| `/usr/lib/module?`, `/lib/module?`, `/run/reboot-required`, `/sys/fs/pstor?`, `/var/cras?` | installed kernels, pending reboot, crash dumps: names and times, not contents |

`/usr/lib/module?` and its like stand for the directory itself. Braces are
for this page; the manifest has one entry each.

### Items

`system`, `cpu`, `memory`, `node`, `dimm`, `pci`, `usb`, `disk` (with its
partitions), `module`, `boot`, `warning`. A GPU is a PCI device of the display
or accelerator class. The hypervisor comes from the vendor and product name,
which on a cloud is the instance type (`m5.large`); no metadata service is
asked. In a container most of `/sys` describes the machine below it; the view
says so when the host's machine type is container.

### Serial numbers and other values

- **Serial numbers and UUIDs** identify the asset and, at some vendors, its
  owner's warranty. They need `inventory:secrets` (operator and admin). Others
  see that there is one. MCP hides them unless secret values are allowed.
- **Module parameters** and the **kernel command line** need the same, and a
  `masked` policy masks secrets in them for everyone. The value of a parameter
  whose name has `key`, `pass`, `secret`, `token` or `psk` never leaves the
  host.
- Everything else needs `inventory:read`.

### Health rules (`hardware.<rule>`)

| Severity | Rules |
|---|---|
| high | `memory_uncorrected`, `raid_degraded`, `disk_offline`, `kernel_oops`, `machine_check` |
| medium | `memory_corrected`, `crash_dump`, `cpu_vulnerable` |
| low | `oom_kills`, `reboot_pending`, `module_unsigned` |

They show in this view only, not in Security findings: most are not about
security, and a guest cannot fix what its hypervisor does not pass on. An
alert rule of its own, `host_health`, opens alerts for them; it is off by
default.

### SMART: left out

It needs `smartctl` or an ioctl on the raw disk, which takes root and the
right to read the whole disk. No file has it. The state the kernel reports and
degraded RAID are what files give.

### Server, UI and limits

- The items go into `host_audits` and `host_audit_items`, which #478 brings,
  with its collecting and listing. Migration 000089 adds the switch
  `collect_hardware` and makes the kind a source of alerts.
- `GET hosts/{hid}/hardware`, `…/hardware/items` (by type),
  `POST …/hardware/refresh`, and MCP tools for the same.
- View **Hardware** (System): findings, facts, memory modules, and tables of
  devices and modules; a tab for boots and kernel errors.
- 2 000 PCI and USB devices each, 2 000 disks, 1 000 modules with 64
  parameters of 256 bytes, 256 memory modules, 4 MiB of `*.ids`.

Not covered: SMART, firmware of devices, sensors, GPU details of vendor
drivers, the kernel version of past boots, kernel errors on hosts without
systemd, macOS and Windows.
