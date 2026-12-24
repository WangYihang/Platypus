# Recognising a machine by its hardware (#634)

**Status: agent and server are built, the web UI is not yet.** For after v2.0.0, on top of #624. Today a host is known by
the ID of its operating system. That ID is new after an installation, and the
same on every clone. This adds the ID of the hardware. It is **a hint, never a
proof**: what a host reports is its own claim, and a person decides.

## The rule

> Two hosts are the same machine if they report the same hardware ID. If one of
> them has none, the same model and serial number count instead.

- **Hardware ID**: the UUID in the firmware (SMBIOS), or that of the Mac.
- **The serial number counts only on physical machines.** An OpenStack operator
  can give all VMs of a server the server's serial number (`sysinfo_serial`).
- **What two hosts report that are online together counts for neither.** It is a
  copy or a value of the vendor. This also covers junk that no list knows. An offer
  therefore needs that every other host with the value stopped before the new one
  came, or within an hour after. This is looked at again whenever somebody opens the
  page and when the host is replaced.
- **Junk is no value**: empty, one repeated character, `To be filled by O.E.M.`,
  `Default string`, `System Serial Number`, `0123456789` and the like, and
  `03000200-0400-0500-0006-000700080009`.
- **A missing value says nothing**: neither the same nor different.
- **MAC addresses never count.** The VM this was written in has
  `02:fc:00:00:00:01`, and Linux calls that its permanent address.
- One hardware ID can be written in two ways: Linux and Windows read the first three
  groups in a different byte order on firmware before SMBIOS 2.6, as on Azure
  generation 1. The server stores the ID as reported, so it equals that of
  `dmidecode`, and compares both spellings.

## Where the values come from

The agent reads them in its own code, with the rights that it has. No plugin gets
a new permission. (T) tried in a VM with Linux 6.8, (S) read in the source code,
(D) in the vendor's documents, (C) only claimed by third parties or known from
experience: to be tried before the release.

| System | Hardware ID and serial number | Without root |
|---|---|---|
| Linux, x86 | `/sys/class/dmi/id/product_uuid`, `product_serial` (T) | neither (T); model yes |
| Linux, ARM boards | none; `/sys/firmware/devicetree/base/serial-number` (C) | the same (C) |
| Windows | `GetSystemFirmwareTable("RSMB")` (D) | the same (C); the service is LocalSystem |
| macOS | `IOPlatformUUID`, already the machine ID, and `IOPlatformSerialNumber` | the same (C) |
| FreeBSD | `kenv smbios.system.uuid`, `.serial` | the same, unless `security.bsd.unprivileged_kenv_read=0` (S) |
| OpenBSD | `sysctl hw.uuid`, `hw.serialno` | the same (S) |
| NetBSD | `sysctl machdep.dmi.system-uuid`, `system-serial` | serial numbers can be private (S) |
| Android | none | none |
| Container | **none, on purpose**: root in it reads the ID of the machine below (T) | none |

Containers have to be recognised better first: `DetectContainer` misses Podman and
Kubernetes where only cgroup v2 is mounted (S). It needs `/run/.containerenv`,
`container=` in the environment of process 1, and `KUBERNETES_SERVICE_HOST`. If it
still misses one, the host below is online too, so the ID counts for neither.

| Virtual machine | A clone gets | Migration, stop and start |
|---|---|---|
| Azure | a new ID (D) | keeps it (D) |
| Google Cloud | a new ID: unique for each VM (D) | keeps it for the life of the VM (D) |
| AWS | a new ID (C) | the instance ID stays (D), the hardware ID should (C) |
| libvirt `virt-clone` | a new ID (S) | keeps it (C) |
| Proxmox | a new ID (C) | keeps it (C) |
| VirtualBox | a new ID, unless told to keep it (D) | keeps it (C) |
| VMware | a new ID after *I copied it*; **vApp copies keep the old one** by default (D) | keeps it (C) |
| Hyper-V | **the old ID**, also with *create a new unique ID* (C) | keeps it (C) |
| QEMU without `-uuid`, Firecracker | none (T) | none |

## Four uses

**Installed again.** The offer of #624 stays as it is: other host offline or
archived, replace or keep both, *keep both* is remembered, a removed host is never
offered. New is that the hardware ID is enough. If the machine ID points to
one host and the hardware ID to another, the hardware ID decides. *Replace* and *Keep
both* are as in #624; a host that waits for approval can carry the hint too.

The agent sends the values **when it enrolls**, and again with each connection.
The hardware plugin of Linux runs only after the approval, so whoever approves
would not see the hint, and it is most useful there. A match changes nothing about the
approval: a token that approves by itself still does. The answer to the agent
says nothing of a match, so nobody can use a token to ask which machines exist.

**Clones.** With #624 a new clone works at once, and is asked about if the
original is offline. If both report a hardware ID and these differ, it is not
asked about any more, and its page says whose clone it is. This is safe: the clone stays a host of its own, with nothing of the
original. Who lies about the hardware hides only a hint. An older agent that sends
the machine ID of another host when it enrolls waits for approval as before, since
it reports no hardware.

**Another machine behind the same agent**, such as a disk moved to another
server. If a host reports another hardware ID than the stored one, it goes on
working, the server stores the new one, and the timeline shows one entry
*Different machine* with both. It is a row of `host_inventory_changes`, so search,
retention and masking exist. At most one a day for each host: two copies
of one agent would take turns, and #624's duplicate notice already tells of them. The
alert rule `machine_changed` is off by default. The Linux collector's entry for
the machine leaves out the serial number then, so that there are not two.

**Finding and counting.** The search of the host list finds a hardware ID or
serial number. Above the list: *41 hosts, 38 machines*, with a filter for machines
that have several hosts. A host without values counts as a machine of its own, and so
does each of several that are online together; a container counts as none.

## What stays as it is

- **Tokens bound to a machine ID.** Such a binding prevents mistakes, not attacks,
  and nobody knows the hardware ID of a machine before it is there.
- **After the upgrade nothing appears.** Columns are empty until the new agent
  reports, and the first value is stored without an entry. An offer needs two
  hosts that both reported, so a machine is recognised only if its new agent was
  connected once. Values that the Linux collector stored are not used for it.
- **Old agents** report nothing, and the rules of #624 go on for them.

## Who sees it

The hardware ID and serial number are masked without `inventory:secrets`, as in
the hardware view: page, API, MCP, timeline, report and exports. Searching by them needs
it too, or a viewer could guess them. The offer says *same hardware ID* without the
value. Alerts and webhooks name the host and *different machine*, no value.
Metrics, logs and traces have none.

## How it looks

Drawings in Chinese, 1440 and 390 wide: folder `634` on `claude/634-shots`.

- **Offer**: as in #624, with the reason: *Same hardware ID, new system*, or
  *Same model and serial number*.
- **Host page**: *Hardware ID* and *Serial number* below *Machine ID*.
- **Clone**: the row says *Same as on web-01, but another machine: a clone*, with the
  command that gives the system an ID of its own. No badge.
- **"Weak identity" goes away.** The user cannot act on it. The row *Machine ID* says
  instead: *None. If the agent is installed again, this will be a new host*; and
  nothing if there is a hardware ID.

## Left out

Percentages, disks and MAC addresses as evidence, TPM, IDs from cloud metadata
services, matching across projects, automatic replacement, a list of junk values
to edit.

## Steps

1. Agent: read and report on all systems, recognise containers. Server: store, one
   migration, show on the page.
2. The offer by hardware, silent clones, *Weak identity* removed.
3. The timeline entry and the alert rule.
4. Search and count.

Before the release: clone and move a VM on Hyper-V, VMware and AWS, and look at a
physical machine with each system.

## Decisions

1. **The agent reports before the approval** (owner), so whoever approves sees the
   hint. *Reject* deletes what the machine reported.
2. **No hint for agents without root on Linux.** The page of such a host says why.
   Only the MAC address could help, and it would also match a USB network adapter
   that went to a colleague.

## Sources

[Azure](https://azure.microsoft.com/en-us/blog/accessing-and-using-azure-vm-unique-id/),
[byte order on Azure](https://sources.debian.org/src/cloud-init/25.3-2/cloudinit/sources/azure/identity.py),
[Google Cloud](https://docs.cloud.google.com/compute/docs/instances/get-uuid),
[AWS](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-instance-lifecycle.html),
[OpenStack](https://github.com/openstack/nova/blob/master/nova/conf/libvirt.py),
[virt-clone](https://github.com/virt-manager/virt-manager/blob/main/virtinst/cloner.py),
[Proxmox](https://forum.proxmox.com/threads/clone-vm-without-changing-the-uuid.184158/),
[VirtualBox](https://docs.oracle.com/en/virtualization/virtualbox/6.0/user/vboxmanage-clonevm.html),
VMware [copies](https://knowledge.broadcom.com/external/article/320246) and
[vApps](https://knowledge.broadcom.com/external/article/321451),
[Hyper-V](https://docs.alloysoftware.com/alloyscan/help/web/troubleshooting.htm),
[Linux](https://github.com/torvalds/linux/blob/master/drivers/firmware/dmi_scan.c),
[Windows](https://learn.microsoft.com/en-us/windows/win32/api/sysinfoapi/nf-sysinfoapi-getsystemfirmwaretable),
[FreeBSD](https://github.com/freebsd/freebsd-src/blob/main/sys/kern/kern_environment.c),
[OpenBSD](https://github.com/openbsd/src/blob/master/sys/kern/kern_sysctl.c),
[NetBSD](https://github.com/NetBSD/src/blob/trunk/sys/dev/smbios_platform.c).
