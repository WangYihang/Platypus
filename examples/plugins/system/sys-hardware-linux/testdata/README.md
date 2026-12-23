# Outputs of smartctl

Each file is what `smartctl --json=c -H -A -i -n standby DEVICE` prints.
**None comes from a physical disk.**

Recorded with smartctl 7.4 in a virtual machine (QEMU 8.2, Linux 6.8), from
disks that QEMU emulates:

| File | Disk |
|---|---|
| `nvme-healthy.json` | `-device nvme` |
| `nvme-critical-warning.json` | the same with `smart_critical_warning=4` |
| `sata-healthy.json` | `-device ide-hd` on AHCI |
| `permission-denied.json` | the SATA disk, as a user that may not open it |
| `unknown-device.json` | a virtio disk |

Constructed: a recording from above, with values changed by hand to what
smartctl prints in its documented format for such a disk. No disk, emulated or
real, ever gave these:

| File | From | Changed |
|---|---|---|
| `sata-bad-sectors.json` | `sata-healthy.json` | attributes 5, 9, 197, 198, 199 |
| `sata-failing.json` | `sata-bad-sectors.json` | the disk says that it fails; exit status 24 |
| `nvme-failing.json` | `nvme-critical-warning.json` | spare below its limit, media errors, wear 104 % |
| `sata-standby.json` | `sata-healthy.json` | only the message that the disk sleeps; exit status 2 |
| `sata-smart-disabled.json` | `sata-healthy.json` | SMART switched off, without values |
