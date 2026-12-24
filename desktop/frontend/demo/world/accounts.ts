// The accounts and groups of a host, as /etc/passwd and /etc/group have them.

import { world } from "./current";
import { textOf } from "./files";
import type { Host } from "./host";

export type Account = [name: string, uid: number, gid: number, text: string, home: string, shell?: string];

const NOLOGIN = "/usr/sbin/nologin";
/** The account that everybody who deploys shares. */
export const DEPLOY = "deploy";
/** The accounts that people have: the visitor's own, and the shared one. */
export const logins = () => [world.visitor.account, DEPLOY];
const people = (): Account[] => [[world.visitor.account, 1000, 1000, world.visitor.fullName, `/home/${world.visitor.account}`, "/bin/bash"], [DEPLOY, 1001, 1001, "", `/home/${DEPLOY}`, "/bin/bash"]];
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
const accountsOf = ({ facts: { system }, role }: Host): Account[] => [...(system.family === "rhel" ? ROCKY : DEBIAN), ...(role.accounts ?? []), ...people()];

/** The number of an account that is known by its name only. */
export const uidOf = (name: string): number => [...ROCKY, ...DEBIAN, ...Object.values(world.roles).flatMap((r) => r.accounts ?? []), ...people()].find(([n]) => n === name)?.[1] ?? 0;

const lines = (all: string[]) => `${all.join("\n")}\n`;

export const passwd = (h: Host) => lines(accountsOf(h).map(([name, uid, gid, text, home, shell = h.facts.system.family === "rhel" ? "/sbin/nologin" : NOLOGIN]) => `${name}:x:${uid}:${gid}:${text}:${home}:${shell}`));

/** The group whose members may do everything with sudo. */
export const admins = (h: Host) => (h.facts.system.family === "rhel" ? "wheel" : "sudo");

export function group(h: Host): string {
    const own = accountsOf(h).filter(([name, , gid]) => !["nobody", "sync", "shutdown", "halt", "operator", "sshd", "_apt", "_rpc", "statd"].includes(name) && gid !== 100).map(([name, , gid]) => `${name}:x:${gid}:`);
    const rhel = admins(h) === "wheel";
    return lines([...own, ...(rhel ? [`wheel:x:10:${world.visitor.account}`, "users:x:100:", "nobody:x:65534:"] : [`adm:x:4:${world.visitor.account}`, `sudo:x:27:${world.visitor.account}`, "users:x:100:", "nogroup:x:65534:"]), ...(h.role.docker ? [`docker:x:988:${DEPLOY}`] : [])]);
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
