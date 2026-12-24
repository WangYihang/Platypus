// What every host has: the files of a small Linux and its first services.

import type { Host } from "./host";
import { hex } from "./random";
import { type Spec, plant, withMeta } from "./spec";
import { PASSWORDS_ALLOWED } from "./story";
import { MB, MINUTE, ago } from "./time";

const PASSWD = [
    "root:x:0:0:root:/root:/bin/bash",
    "daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin",
    "www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin",
    "systemd-timesync:x:991:991::/:/usr/sbin/nologin",
    "sshd:x:990:65534::/run/sshd:/usr/sbin/nologin",
    "ada:x:1000:1000:Ada:/home/ada:/bin/bash",
    "deploy:x:1001:1001::/home/deploy:/bin/bash",
];

export const UIDS: Record<string, number> = Object.fromEntries(PASSWD.map((line) => [line.split(":")[0]!, Number(line.split(":")[2])]));

const lines = (...all: string[]) => `${all.join("\n")}\n`;

const osRelease = ({ facts: { system } }: Host) =>
    lines(`PRETTY_NAME="${system.name}"`, `NAME="${system.name.split(" ")[0]}"`, `VERSION_ID="${system.family === "rhel" ? system.version : system.version.split(".").slice(0, system.platform === "ubuntu" ? 2 : 1).join(".")}"`, `ID=${system.platform}`, `ID_LIKE=${system.family}`);

const fstab = (host: Host) =>
    lines("# <file system> <mount point> <type> <options> <dump> <pass>", ...host.files.disks.map((d) => `${d.device} ${d.mountpoint} ${d.fstype} defaults 0 ${d.mountpoint === "/" ? 1 : 2}`));

/** Of mail-01 it accepts passwords, since ada changed it. */
const sshd = (host: Host) => {
    const text = (passwords: string) => lines("Port 22", "PermitRootLogin prohibit-password", `PasswordAuthentication ${passwords}`, "X11Forwarding no");
    return host.facts.role === "mail" ? withMeta({ at: PASSWORDS_ALLOWED }, text("yes")) : text("no");
};

const etc = (host: Host) => ({
    hostname: lines(host.facts.name),
    hosts: lines("127.0.0.1 localhost", `${host.facts.ip} ${host.facts.name}.example.com ${host.facts.name}`),
    "os-release": osRelease(host),
    fstab: fstab(host),
    passwd: lines(...PASSWD),
    "machine-id": lines(hex(host.id, 32)),
    "resolv.conf": lines("search example.com", "nameserver 192.0.2.53"),
    crontab: lines("SHELL=/bin/sh", "17 * * * * root run-parts /etc/cron.hourly", "25 6 * * * root run-parts /etc/cron.daily"),
    group: lines("root:x:0:", "sudo:x:27:ada", "docker:x:988:deploy", "ada:x:1000:", "deploy:x:1001:"),
    shadow: withMeta({ mode: 0o640 }, lines("root:*:20012:0:99999:7:::", "ada:!:20012:0:99999:7:::", "deploy:!:20012:0:99999:7:::")),
    sudoers: withMeta({ mode: 0o440 }, lines("Defaults env_reset", "root ALL=(ALL:ALL) ALL", "%sudo ALL=(ALL:ALL) ALL", "@includedir /etc/sudoers.d")),
    "sudoers.d": { "90-deploy": withMeta({ mode: 0o440 }, lines("deploy ALL=(root) NOPASSWD: /usr/bin/systemctl, /usr/bin/journalctl, /usr/bin/docker")) },
    ssh: { sshd_config: sshd(host), ssh_host_ed25519_key: withMeta({ mode: 0o600 }, 411), "ssh_host_ed25519_key.pub": lines(`ssh-ed25519 ${hex(`${host.id} host key`, 60)} root@${host.facts.name}`) },
    systemd: { system: {} },
});

const usr = {
    bin: { bash: 1.4 * MB, curl: 0.3 * MB, python3: 7.7 * MB, tar: 0.5 * MB, ssh: 0.9 * MB },
    lib: { "libc.so.6": 2.1 * MB, "libcrypto.so.3": 5 * MB, firmware: { "linux-firmware.bin": 612 * MB }, modules: { "modules.img": 421 * MB }, python3: { "stdlib.zip": 96 * MB } },
    share: { doc: { "all.tar": 88 * MB }, locale: { "locale-archive": 214 * MB }, man: { "man.db": 31 * MB } },
};

const syslog = (host: Host) =>
    lines(...Array.from({ length: 60 }, (_, i) => `${stamp(ago((60 - i) * 17 * MINUTE))} ${host.facts.name} CRON[${3100 + i * 13}]: (root) CMD (run-parts /etc/cron.hourly)`));

/** The time as a log has it: Mar 04 02:11:09. */
export function stamp(unix: number): string {
    const [, day, month, , time] = new Date(unix * 1000).toUTCString().split(" ");
    return `${month} ${day} ${time}`;
}

const rhel = (host: Host) => host.facts.system.family === "rhel";

/** Where the package manager keeps its things. */
const packageFiles = (host: Host): Record<string, Spec> =>
    rhel(host)
        ? { cache: { dnf: { "baseos.solv": 31 * MB, "appstream.solv": 74 * MB } }, lib: { rpm: { "rpmdb.sqlite": 118 * MB }, systemd: {} } }
        : { cache: { apt: { archives: { "old-packages.deb": 164 * MB } } }, lib: { dpkg: { status: 3.2 * MB }, systemd: {} } };

export function baseFiles(host: Host) {
    plant(host.files, "/", {
        boot: { [`vmlinuz-${host.facts.system.kernel}`]: 14.2 * MB, [`initrd.img-${host.facts.system.kernel}`]: 68 * MB },
        etc: etc(host),
        home: {
            ada: withMeta({ owner: "ada" }, { ".bashrc": lines("alias ll='ls -l'"), ".ssh": withMeta({ mode: 0o700 }, { authorized_keys: withMeta({ mode: 0o600 }, lines("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoKeyOfNobody ada@laptop")) }) }),
            deploy: withMeta({ owner: "deploy" }, { ".bashrc": lines("umask 022"), ".ssh": withMeta({ mode: 0o700 }, { authorized_keys: withMeta({ mode: 0o600 }, lines("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoKeyOfNobodyEither ben@desk")) }) }),
        },
        opt: { platypus: { "platypus-agent": 24.6 * MB } },
        root: withMeta({ mode: 0o700 }, { ".bashrc": lines("alias ll='ls -l'"), ".profile": lines(". ~/.bashrc") }),
        srv: {},
        tmp: withMeta({ mode: 0o1777, days: 1 }, {}),
        usr,
        var: {
            ...packageFiles(host),
            log: withMeta({ days: 0 }, { [rhel(host) ? "messages" : "syslog"]: syslog(host), [rhel(host) ? "secure" : "auth.log"]: withMeta({ mode: 0o640 }, 1.8 * MB), [rhel(host) ? "messages-1" : "syslog.1"]: withMeta({ days: 1 }, 11 * MB), journal: { "system.journal": 176 * MB } }),
            tmp: {},
        },
    });
}

export function baseServices(host: Host) {
    const root = (command: string, cpu: number, memory: number, threads = 1) => ({ command, user: "root", cpu: cpu || 0.004, memory: memory * MB, threads });
    host.add({ name: "systemd-journald.service", description: "Journal Service", program: root("/usr/lib/systemd/systemd-journald", 0.1, 38) });
    host.add({ name: "systemd-udevd.service", description: "Rule-based Manager for Device Events and Files", program: root("/usr/lib/systemd/systemd-udevd", 0, 9) });
    host.add({ name: "systemd-timesyncd.service", description: "Network Time Synchronization", program: { ...root("/usr/lib/systemd/systemd-timesyncd", 0, 7), user: "systemd-timesync" } });
    const [cron, ssh] = rhel(host) ? ["crond.service", "OpenSSH server daemon"] : ["cron.service", "OpenBSD Secure Shell server"];
    host.add({ name: cron, description: "Regular background program processing daemon", program: root(`/usr/sbin/${cron.split(".")[0]} ${rhel(host) ? "-n" : "-f"}`, 0, 3) });
    host.add({ name: host.sshd, description: ssh, program: root("sshd: /usr/sbin/sshd -D [listener]", 0, 8), ports: [{ port: 22 }] });
    host.add({ name: "platypus-agent.service", description: "Platypus agent", program: root("/opt/platypus/platypus-agent run", 0.3, 46, 14) });
}
