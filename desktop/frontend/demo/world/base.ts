// What every host has: the files of a small Linux and its first services.

import { DEPLOY, admins, group, passwd } from "./accounts";
import { world } from "./current";
import type { Host } from "./host";
import type { Person } from "./people";
import { hash, hex } from "./random";
import { type Spec, plant, withMeta } from "./spec";
import { MB } from "./time";

const lines = (...all: string[]) => `${all.join("\n")}\n`;

const rhel = (host: Host) => host.facts.system.family === "rhel";

const osRelease = ({ facts: { system } }: Host) =>
    lines(`PRETTY_NAME="${system.name}"`, `NAME="${system.name.split(" ")[0]}"`, `VERSION_ID="${system.family === "rhel" ? system.version : system.version.split(".").slice(0, system.platform === "ubuntu" ? 2 : 1).join(".")}"`, `ID=${system.platform}`, `ID_LIKE=${system.family}`);

const fstab = (host: Host) =>
    lines("# <file system> <mount point> <type> <options> <dump> <pass>", ...host.files.disks.map((d) => `${d.device} ${d.mountpoint} ${d.fstype} defaults 0 ${d.mountpoint === "/" ? 1 : 2}`));

const sshd = (host: Host) => {
    const text = (passwords: string) => lines("Port 22", "PermitRootLogin prohibit-password", `PasswordAuthentication ${passwords}`, "X11Forwarding no");
    return host.facts.passwordsSince ? withMeta({ at: host.facts.passwordsSince }, text("yes")) : text("no");
};

const cron = (host: Host): Record<string, Spec> =>
    rhel(host)
        ? { crontab: lines("SHELL=/bin/bash", "PATH=/sbin:/bin:/usr/sbin:/usr/bin", "MAILTO=root"), "cron.d": { "0hourly": lines("01 * * * * root run-parts /etc/cron.hourly") }, "cron.daily": { logrotate: script("/usr/sbin/logrotate /etc/logrotate.conf") } }
        : {
              crontab: lines("SHELL=/bin/sh", "17 * * * * root run-parts --report /etc/cron.hourly", "25 6 * * * root run-parts --report /etc/cron.daily", "47 6 * * 7 root run-parts --report /etc/cron.weekly", "52 6 1 * * root run-parts --report /etc/cron.monthly"),
              "cron.daily": { "apt-compat": script("exec /usr/lib/apt/apt.systemd.daily"), dpkg: script("/usr/libexec/dpkg/dpkg-db-backup"), logrotate: script("/usr/sbin/logrotate /etc/logrotate.conf"), "man-db": script("mandb --quiet") }, "cron.weekly": { "man-db": script("mandb --quiet --create") },
          };
const script = (command: string) => withMeta({ mode: 0o755 }, lines("#!/bin/sh", "set -e", command));

const etc = (host: Host) => ({
    hostname: lines(host.facts.name),
    hosts: lines("127.0.0.1 localhost", `${host.facts.ip} ${host.facts.name}.example.com ${host.facts.name}`),
    "os-release": osRelease(host),
    fstab: fstab(host),
    passwd: passwd(host),
    "machine-id": lines(hex(host.id, 32)),
    "resolv.conf": lines("search example.com", `nameserver ${host.project.network.dns}`),
    ...cron(host),
    group: group(host),
    shadow: withMeta({ mode: 0o640 }, lines("root:*:20012:0:99999:7:::", `${world.visitor.account}:!:20012:0:99999:7:::`, "deploy:!:20012:0:99999:7:::")),
    sudoers: withMeta({ mode: 0o440 }, lines("Defaults env_reset", "root ALL=(ALL:ALL) ALL", `%${admins(host)} ALL=(ALL:ALL) ALL`, "@includedir /etc/sudoers.d")),
    "sudoers.d": { "90-deploy": withMeta({ mode: 0o440 }, lines("deploy ALL=(root) NOPASSWD: /usr/bin/systemctl, /usr/bin/journalctl, /usr/bin/docker")) },
    ssh: { sshd_config: sshd(host), ssh_host_ed25519_key: withMeta({ mode: 0o600 }, 411), "ssh_host_ed25519_key.pub": lines(`ssh-ed25519 ${hex(`${host.id} host key`, 60)} root@${host.facts.name}`) },
    systemd: { system: {} },
});

/** Lines of the journal that no service wrote. */
export const KERNEL = "kernel";

const usr = {
    bin: { bash: 1.4 * MB, curl: 0.3 * MB, python3: 7.7 * MB, tar: 0.5 * MB, ssh: 0.9 * MB },
    lib: { "libc.so.6": 2.1 * MB, "libcrypto.so.3": 5 * MB, firmware: { "linux-firmware.bin": 612 * MB }, modules: { "modules.img": 421 * MB }, python3: { "stdlib.zip": 96 * MB } },
    share: { doc: { "all.tar": 88 * MB }, locale: { "locale-archive": 214 * MB }, man: { "man.db": 31 * MB } },
};

/** What differs from host to host without a reason that anybody knows. */
const about = (host: Host, bytes: number, salt: number) => Math.round(bytes * (0.35 + 1.9 * hash(host.seed, salt)));

/** Where the package manager keeps its things. */
const packageFiles = (host: Host): Record<string, Spec> =>
    rhel(host)
        ? { cache: { dnf: { "baseos.solv": 31 * MB, "appstream.solv": 74 * MB } }, lib: { rpm: { "rpmdb.sqlite": 118 * MB }, systemd: {} } }
        : { cache: { apt: { archives: { "old-packages.deb": about(host, 164 * MB, 91) } } }, lib: { dpkg: { status: 3.2 * MB }, systemd: {} } };

/** The folder of somebody who comes with a key; the end of the key makes it another one. */
const home = (owner: string, profile: string, end: string, who?: Person) =>
    withMeta({ owner }, { ".bashrc": lines(profile), ".ssh": withMeta({ mode: 0o700 }, { authorized_keys: withMeta({ mode: 0o600 }, lines(`ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoKeyOfNobody${end} ${who?.name}@${who?.computer}`)) }) });

export function baseFiles(host: Host) {
    plant(host.files, "/", {
        boot: { [`vmlinuz-${host.facts.system.kernel}`]: 14.2 * MB, [`initrd.img-${host.facts.system.kernel}`]: 68 * MB },
        etc: etc(host),
        home: {
            [world.visitor.account]: home(world.visitor.account, "alias ll='ls -l'", "", world.visitor),
            [DEPLOY]: home(DEPLOY, "umask 022", "Either", world.people.find((p) => p.account === DEPLOY)),
        },
        opt: { platypus: { "platypus-agent": 24.6 * MB } },
        root: withMeta({ mode: 0o700 }, { ".bashrc": lines("alias ll='ls -l'"), ".profile": lines(". ~/.bashrc") }),
        srv: {},
        tmp: withMeta({ mode: 0o1777, days: 1 }, {}),
        usr,
        var: {
            ...packageFiles(host),
            log: withMeta({ days: 0 }, { [rhel(host) ? "secure" : "auth.log"]: withMeta({ mode: 0o640 }, about(host, 1.8 * MB, 93)), [rhel(host) ? "messages-1" : "syslog.1"]: withMeta({ days: 1 }, about(host, 11 * MB, 94)), journal: { "system.journal": about(host, 610 * MB, 92) } }),
            tmp: {},
        },
    });
}

/** What the kernel said as it started; the rest is long gone from the log. */
function kernelLog(host: Host) {
    const { system: { kernel }, bootedAt, memory } = host.facts;
    const say = (after: number, message: string, priority = 6) => host.log(KERNEL, message, priority, bootedAt + after);
    say(0, `Linux version ${kernel}`);
    say(0, `Memory: ${Math.round(memory / 1024)}K available`);
    for (const { device, mountpoint, fstype } of host.files.disks) say(2, fstype === "xfs" ? `XFS (${device.slice(5)}): Mounting V5 Filesystem` : `EXT4-fs (${device.slice(5)}): mounted filesystem with ordered data mode, ${mountpoint === "/" ? "ro" : "rw"}`);
    say(4, "eth0: Link is Up - 1Gbps/Full - flow control off");
}

export function baseServices(host: Host) {
    kernelLog(host);
    const root = (command: string, cpu: number, memory: number, threads = 1) => ({ command, user: "root", cpu: cpu || 0.004, memory: memory * MB, threads });
    host.add({ name: "systemd-journald.service", description: "Journal Service", program: root("/usr/lib/systemd/systemd-journald", 0.1, 38) });
    host.add({ name: "systemd-udevd.service", description: "Rule-based Manager for Device Events and Files", program: root("/usr/lib/systemd/systemd-udevd", 0, 9) });
    host.add({ name: "dbus.service", description: "D-Bus System Message Bus", program: { ...root("/usr/bin/dbus-daemon --system --address=systemd: --nofork --nopidfile --systemd-activation --syslog-only", 0.02, 5), user: rhel(host) ? "dbus" : "messagebus" } });
    host.add({ name: "systemd-logind.service", description: "User Login Management", program: root("/usr/lib/systemd/systemd-logind", 0.01, 8) });
    host.add({ name: "getty@tty1.service", description: "Getty on tty1", program: root("/sbin/agetty -o -p -- \\u --noclear - linux", 0, 2) });
    host.add(rhel(host) ? { name: "chronyd.service", description: "NTP client/server", program: { ...root("/usr/sbin/chronyd -F 2", 0, 5), user: "chrony" } } : { name: "systemd-timesyncd.service", description: "Network Time Synchronization", program: { ...root("/usr/lib/systemd/systemd-timesyncd", 0, 7), user: "systemd-timesync" } });
    const [cron, ssh] = rhel(host) ? ["crond.service", "OpenSSH server daemon"] : ["cron.service", "OpenBSD Secure Shell server"];
    host.add({ name: cron, description: "Regular background program processing daemon", program: root(`/usr/sbin/${cron.split(".")[0]} ${rhel(host) ? "-n" : "-f"}`, 0, 3) });
    host.add({ name: host.sshd, description: ssh, program: root("sshd: /usr/sbin/sshd -D [listener]", 0, 8), ports: [{ port: 22 }] });
    if (host.role.docker) {
        host.add({ name: "containerd.service", description: "containerd container runtime", program: root("/usr/bin/containerd", 0.4, 52, 13) });
        host.add({ name: "docker.service", description: "Docker Application Container Engine", program: root("/usr/bin/dockerd -H fd:// --containerd=/run/containerd/containerd.sock", 0.6, 94, 17) });
    }
    host.add({ name: "platypus-agent.service", description: "Platypus agent", program: root("/opt/platypus/platypus-agent run", 0.3, 46, 14) });
}
