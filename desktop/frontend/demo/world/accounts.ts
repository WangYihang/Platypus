// The accounts and groups of a host, as /etc/passwd and /etc/group have them.

import { textOf } from "./files";
import type { Host } from "./host";

type Account = [name: string, uid: number, gid: number, text: string, home: string, shell?: string];

const NOLOGIN = "/usr/sbin/nologin";
const PEOPLE: Account[] = [["ada", 1000, 1000, "Ada", "/home/ada", "/bin/bash"], ["deploy", 1001, 1001, "", "/home/deploy", "/bin/bash"]];
const ROOT: Account = ["root", 0, 0, "root", "/root", "/bin/bash"];

const DEBIAN: Account[] = [
    ROOT, ["daemon", 1, 1, "daemon", "/usr/sbin"], ["bin", 2, 2, "bin", "/bin"], ["sys", 3, 3, "sys", "/dev"], ["sync", 4, 65534, "sync", "/bin", "/bin/sync"], ["games", 5, 60, "games", "/usr/games"], ["man", 6, 12, "man", "/var/cache/man"],
    ["lp", 7, 7, "lp", "/var/spool/lpd"], ["mail", 8, 8, "mail", "/var/mail"], ["news", 9, 9, "news", "/var/spool/news"], ["uucp", 10, 10, "uucp", "/var/spool/uucp"], ["proxy", 13, 13, "proxy", "/bin"], ["www-data", 33, 33, "www-data", "/var/www"],
    ["backup", 34, 34, "backup", "/var/backups"], ["list", 38, 38, "Mailing List Manager", "/var/list"], ["irc", 39, 39, "ircd", "/run/ircd"], ["_apt", 42, 65534, "", "/nonexistent"], ["nobody", 65534, 65534, "nobody", "/nonexistent"],
    ["systemd-network", 998, 998, "systemd Network Management", "/"], ["systemd-timesync", 991, 991, "systemd Time Synchronization", "/"], ["messagebus", 100, 107, "", "/nonexistent"], ["sshd", 990, 65534, "", "/run/sshd"],
];
const ROCKY: Account[] = [
    ROOT, ["bin", 1, 1, "bin", "/bin"], ["daemon", 2, 2, "daemon", "/sbin"], ["adm", 3, 4, "adm", "/var/adm"], ["lp", 4, 7, "lp", "/var/spool/lpd"], ["sync", 5, 0, "sync", "/sbin", "/bin/sync"], ["shutdown", 6, 0, "shutdown", "/sbin", "/sbin/shutdown"], ["halt", 7, 0, "halt", "/sbin", "/sbin/halt"],
    ["mail", 8, 12, "mail", "/var/spool/mail"], ["operator", 11, 0, "operator", "/root"], ["games", 12, 100, "games", "/usr/games"], ["ftp", 14, 50, "FTP User", "/var/ftp"], ["nobody", 65534, 65534, "Kernel Overflow User", "/"], ["systemd-coredump", 999, 997, "systemd Core Dumper", "/"],
    ["dbus", 81, 81, "System message bus", "/"], ["polkitd", 998, 996, "User for polkitd", "/"], ["tss", 59, 59, "Account used for TPM access", "/"], ["sshd", 74, 74, "Privilege-separated SSH", "/usr/share/empty.sshd"], ["chrony", 997, 995, "chrony system user", "/var/lib/chrony"],
];
/** Those that the packages of a role bring. */
const SERVICES: Record<string, Account[]> = {
    db: [["postgres", 107, 114, "PostgreSQL administrator", "/var/lib/postgresql", "/bin/bash"]],
    cache: [["valkey", 108, 115, "", "/var/lib/valkey"]],
    queue: [["nats", 109, 116, "NATS server", "/var/lib/nats"]],
    files: [["_rpc", 110, 65534, "", "/run/rpcbind"], ["statd", 111, 65534, "", "/var/lib/nfs"]],
    edge: [["haproxy", 112, 118, "", "/var/lib/haproxy"]],
    metrics: [["prometheus", 113, 119, "Prometheus daemon", "/var/lib/prometheus"]],
    mail: [["postfix", 89, 89, "", "/var/spool/postfix"], ["dovecot", 97, 97, "Dovecot IMAP server", "/usr/libexec/dovecot"], ["dovenull", 996, 994, "Dovecot - unauthorized user", "/usr/libexec/dovecot"]],
};

const accountsOf = ({ facts: { system, role } }: Host): Account[] => [...(system.family === "rhel" ? ROCKY : DEBIAN), ...(SERVICES[role] ?? []), ...PEOPLE];

export const UIDS: Record<string, number> = Object.fromEntries([...ROCKY, ...DEBIAN, ...Object.values(SERVICES).flat(), ...PEOPLE].map(([name, uid]) => [name, uid]));

const lines = (all: string[]) => `${all.join("\n")}\n`;

export const passwd = (h: Host) => lines(accountsOf(h).map(([name, uid, gid, text, home, shell = h.facts.system.family === "rhel" ? "/sbin/nologin" : NOLOGIN]) => `${name}:x:${uid}:${gid}:${text}:${home}:${shell}`));

/** The group whose members may do everything with sudo. */
export const admins = (h: Host) => (h.facts.system.family === "rhel" ? "wheel" : "sudo");
export const HAS_DOCKER = new Set(["web", "api", "ci"]);

export function group(h: Host): string {
    const own = accountsOf(h).filter(([name, , gid]) => !["nobody", "sync", "shutdown", "halt", "operator", "sshd", "_apt", "_rpc", "statd"].includes(name) && gid !== 100).map(([name, , gid]) => `${name}:x:${gid}:`);
    const rhel = admins(h) === "wheel";
    return lines([...own, ...(rhel ? ["wheel:x:10:ada", "users:x:100:", "nobody:x:65534:"] : ["adm:x:4:ada", "sudo:x:27:ada", "users:x:100:", "nogroup:x:65534:"]), ...(HAS_DOCKER.has(h.facts.role) ? ["docker:x:988:deploy"] : [])]);
}

const rows = ({ files }: Host, path: string): string[][] => {
    const file = files.find(path);
    return file?.kind === "file" ? textOf(file).split("\n").filter(Boolean).map((line) => line.split(":")) : [];
};

/** The groups and users as the files have them now. */
export const groupsOf = (h: Host) => rows(h, "/etc/group").map(([name = "", , gid, members]) => ({ name, gid: Number(gid), members: members?.split(",").filter(Boolean) ?? [] }));

export function usersOf(h: Host) {
    const groups = groupsOf(h);
    return rows(h, "/etc/passwd").map(([username = "", , uid, gid, fullName = "", home = "", shell = ""]) => ({
        username, uid: Number(uid), gid: Number(gid), fullName, home, shell, isLocked: /(nologin|false)$/.test(shell),
        groups: [...groups.filter((g) => g.gid === Number(gid)), ...groups.filter((g) => g.members.includes(username) && g.gid !== Number(gid))].map((g) => g.name),
    }));
}
