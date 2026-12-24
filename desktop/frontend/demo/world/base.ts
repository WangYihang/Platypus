// What every host has: the files of a small Linux and its first services.

import type { Host } from "./host";
import { hex } from "./random";
import { plant, withMeta } from "./spec";
import { DAY, HOUR, MB, MINUTE, ago } from "./time";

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
    lines(`PRETTY_NAME="${system.name}"`, `NAME="${system.name.split(" ")[0]}"`, `VERSION_ID="${system.version}"`, `ID=${system.platform}`, `ID_LIKE=${system.family}`);

const fstab = (host: Host) =>
    lines("# <file system> <mount point> <type> <options> <dump> <pass>", ...host.files.disks.map((d) => `${d.device} ${d.mountpoint} ${d.fstype} defaults 0 ${d.mountpoint === "/" ? 1 : 2}`));

const etc = (host: Host) => ({
    hostname: lines(host.facts.name),
    hosts: lines("127.0.0.1 localhost", `${host.facts.ip} ${host.facts.name}.example.com ${host.facts.name}`),
    "os-release": osRelease(host),
    fstab: fstab(host),
    passwd: lines(...PASSWD),
    "machine-id": lines(hex(host.id, 32)),
    "resolv.conf": lines("search example.com", "nameserver 192.0.2.53"),
    crontab: lines("SHELL=/bin/sh", "17 * * * * root run-parts /etc/cron.hourly", "25 6 * * * root run-parts /etc/cron.daily"),
    ssh: { sshd_config: lines("Port 22", "PermitRootLogin prohibit-password", "PasswordAuthentication no", "X11Forwarding no") },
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

export function baseFiles(host: Host) {
    plant(host.files, "/", {
        boot: { [`vmlinuz-${host.facts.system.kernel}`]: 14.2 * MB, [`initrd.img-${host.facts.system.kernel}`]: 68 * MB },
        etc: etc(host),
        home: {
            ada: withMeta({ owner: "ada" }, { ".bashrc": lines("alias ll='ls -l'"), ".ssh": withMeta({ mode: 0o700 }, { authorized_keys: withMeta({ mode: 0o600 }, lines("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoKeyOfNobody ada@laptop")) }) }),
            deploy: withMeta({ owner: "deploy" }, { ".bashrc": lines("umask 022") }),
        },
        opt: { platypus: { "platypus-agent": 24.6 * MB } },
        root: withMeta({ mode: 0o700 }, { ".bashrc": lines("alias ll='ls -l'"), ".profile": lines(". ~/.bashrc") }),
        srv: {},
        tmp: withMeta({ mode: 0o1777, days: 1 }, {}),
        usr,
        var: {
            cache: { apt: { archives: { "old-packages.deb": 164 * MB } } },
            lib: { dpkg: { status: 3.2 * MB }, systemd: {} },
            log: withMeta({ days: 0 }, { syslog: syslog(host), "auth.log": withMeta({ mode: 0o640 }, 1.8 * MB), "syslog.1": 11 * MB, journal: { "system.journal": 176 * MB } }),
            tmp: {},
        },
    });
}

export function baseServices(host: Host) {
    const root = (command: string, cpu: number, memory: number, threads = 1) => ({ command, user: "root", cpu, memory: memory * MB, threads });
    host.add({ name: "systemd-journald.service", description: "Journal Service", program: root("/usr/lib/systemd/systemd-journald", 0.1, 38) });
    host.add({ name: "systemd-udevd.service", description: "Rule-based Manager for Device Events and Files", program: root("/usr/lib/systemd/systemd-udevd", 0, 9) });
    host.add({ name: "systemd-timesyncd.service", description: "Network Time Synchronization", program: { ...root("/usr/lib/systemd/systemd-timesyncd", 0, 7), user: "systemd-timesync" } });
    host.add({ name: "cron.service", description: "Regular background program processing daemon", program: root("/usr/sbin/cron -f", 0, 3) });
    host.add({ name: "ssh.service", description: "OpenBSD Secure Shell server", program: root("sshd: /usr/sbin/sshd -D [listener]", 0, 8), ports: [{ port: 22 }] });
    host.add({ name: "platypus-agent.service", description: "Platypus agent", program: root("/opt/platypus/platypus-agent run", 0.3, 46, 14) });
    host.log("ssh.service", "Accepted publickey for ada from 198.51.100.77 port 51842 ssh2: ED25519", 6, ago(3 * DAY + 2 * HOUR));
    host.log("ssh.service", "Connection closed by invalid user admin 203.0.113.200 port 40122 [preauth]", 6, ago(5 * HOUR));
}
