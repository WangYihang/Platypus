// What the plugins of Windows and macOS answer. Those of Linux are in plugins.ts and
// plugin_lists.ts; the names of the fields are those of each plugin.

import type { Host, LogLine, Service } from "../world/host";
import { outside } from "../world/paths";
import * as darwin from "../world/systems/darwin";
import * as windows from "../world/systems/windows";
import { firewallRules } from "../world/systems/windows_firewall";
import { GB, KB } from "../world/time";
import { listeners } from "./listeners";
import { type Method, connections, found, unitAction } from "./plugins";

const text = (value: unknown) => (typeof value === "string" ? value : "");

const query = (entry: (l: LogLine) => object): Method => (h, { priority, lines = 200, ...asked }) => {
    const [unit, grep] = [text(asked.unit).toLowerCase(), text(asked.grep).toLowerCase()];
    const wanted = (l: LogLine) => (!unit || l.unit.toLowerCase().includes(unit)) && (!priority || l.priority <= Number(priority)) && l.message.toLowerCase().includes(grep);
    return { entries: h.journal.map((l, i) => ({ l, i })).filter(({ l }) => wanted(l)).slice(-Number(lines)).map(({ l, i }) => ({ timestampUs: l.at * 1e6, unit: l.unit, priority: l.priority, message: l.message, cursor: String(i), ...entry(l) })) };
};

const listening: Method = (h) => ({ listeners: listeners(h).map((l) => ({ proto: l.protocol, localAddr: l.address, localPort: l.port })) });
// Neither plugin says which process it is.
const connected: Method = (h) => ({ connections: connections(h).map(({ pid: _pid, process: _process, ...c }) => c) });

const act: Method = (h, { name, action }) => {
    const wanted = { kickstart: "restart", load: "start", unload: "stop" }[String(action)] ?? String(action);
    const service = h.service(String(name));
    if (service && h.os === "windows" && action === "disable") service.starts = "disabled";
    if (service && h.os === "windows" && action === "enable") service.starts = "automatic";
    const error = unitAction(h, String(name), wanted);
    return error ? { ok: false, exitCode: 1, error } : { ok: true, exitCode: 0 };
};

const units = (unit: (s: Service) => object): Method => (h, { filter }) => {
    const all = h.services.map(unit).filter((u) => found(JSON.stringify(u), filter)).sort((a, b) => (JSON.stringify(a).toLowerCase() < JSON.stringify(b).toLowerCase() ? -1 : 1));
    return { units: all, totalCount: all.length };
};

const percent = (used: number, total: number) => Math.ceil((used / total) * 100);

export const WINDOWS: Record<string, Method> = {
    "services-windows list_units": units((s) => ({ name: s.name, displayName: s.description, status: s.state === "active" ? "running" : "stopped", startType: s.starts })),
    "services-windows unit_action": act,
    "tasks-windows list_tasks": (h, { include_disabled: all }) => ({
        tasks: windows.tasksOf(h).filter((t) => all || !t.disabled).map((t) => ({
            taskName: t.name, taskPath: t.path, state: t.disabled ? "Disabled" : "Ready", triggers: t.trigger ? [t.trigger] : [], actions: [{ execute: t.execute, arguments: t.arguments ?? "", workingDir: "" }], runAsUser: t.user, ...(t.last && { lastRunUnix: t.last, nextRunUnix: t.next }),
        })),
    }),
    "log-windows query": query((l) => ({ identifier: l.unit })),
    "users-windows list_users": (h, { include_system: all }) => {
        const { users, groups } = windows.users(h);
        const computer = h.facts.name.toUpperCase();
        return { users: users.filter((u) => all || !("isSystem" in u)).map((u) => ({ uid: 0, gid: 0, groups: groups.filter(([, members]) => members.includes(u.username)).map(([name]) => name), ...u })), groups: groups.map(([name, members]) => ({ name, gid: 0, members: members.map((m) => `${computer}\\${m}`) })), sudoers: [] };
    },
    "pkg-windows list_installed": (h) => ({ backend: "Get-Package", packages: [...windows.PACKAGES, ...(h.role.programs ?? [])].map(([name, version, arch]) => ({ name, version, arch })) }),
    "pkg-windows list_upgradable": (h) => ({ backend: "winget", updates: [...windows.PACKAGES, ...(h.role.programs ?? [])].filter((p) => p[3]).map(([name, currentVersion, , availableVersion]) => ({ name, currentVersion, availableVersion })) }),
    "firewall-windows list_firewall_rules": (h, { include_disabled: all }) => ({ backend: "netsh", rules: firewallRules(h).filter((r) => all || r.enabled) }),
    "disk-windows list_filesystems": (h) => ({
        filesystems: h.files.disks.map((d) => {
            const used = h.files.used(d);
            return { source: outside(d.mountpoint), fstype: d.fstype, mountpoint: `${outside(d.mountpoint)}\\`, sizeBytes: d.total, usedBytes: used, availableBytes: d.total - used, percentUsed: percent(used, d.total) };
        }),
    }),
    "net-windows list_listeners": listening,
    "net-windows list_connections": connected,
};

/** The system lies on a sealed volume of its own; all of them share the room of one container. */
const SYSTEM_VOLUME = 11.9 * GB;
const volumes = (h: Host) => {
    const [disk] = h.files.disks;
    const used = h.files.used(disk!);
    const row = (source: string, mountpoint: string, usedBytes: number) => ({ source, fstype: "apfs", mountpoint, sizeBytes: disk!.total, usedBytes, availableBytes: disk!.total - used, percentUsed: percent(usedBytes, usedBytes + disk!.total - used) });
    return [row("/dev/disk3s1s1", "/", SYSTEM_VOLUME), row("/dev/disk3s6", "/System/Volumes/VM", 2 * GB + 20 * KB), row("/dev/disk3s2", "/System/Volumes/Preboot", 7.6 * GB), row("/dev/disk3s5", "/System/Volumes/Data", used - SYSTEM_VOLUME - 9.6 * GB)];
};

export const DARWIN: Record<string, Method> = {
    "services-darwin list_units": units((s) => ({ label: s.name, pid: s.pid ?? 0, status: 0, active: s.state === "active" ? "active" : "inactive" })),
    "services-darwin unit_action": act,
    "log-darwin query": query(() => ({})),
    "users-darwin list_users": (h, { include_system: all }) => {
        const { users, ...rest } = darwin.users(h);
        return { users: users.filter((u) => all || !("isSystem" in u)), ...rest };
    },
    "pkg-darwin list_installed": () => ({ backend: "brew", packages: darwin.BREW.map(([name, version]) => ({ name, version })) }),
    "pkg-darwin list_upgradable": () => ({ backend: "brew", updates: darwin.BREW.filter((p) => p[2]).map(([name, currentVersion, availableVersion]) => ({ name, currentVersion, availableVersion })) }),
    "firewall-darwin list_firewall_rules": (_, { include_disabled: all }) => ({
        backend: "pfctl",
        rules: all ? ['scrub-anchor "com.apple/*" all fragment reassemble', 'anchor "com.apple/*" all'].map((raw, i) => ({ id: String(i), name: raw, raw, action: "anchor", enabled: false })) : [],
    }),
    "disk-darwin list_filesystems": (h) => ({ filesystems: volumes(h) }),
    "mounts-darwin list_mounts": (h) => ({
        mounts: [
            ...volumes(h).map(({ source, mountpoint, fstype }) => ({ source, mountpoint, fstype, options: mountpoint === "/" ? "sealed,local,read-only,journaled" : mountpoint.endsWith("Data") ? "local,journaled,nobrowse,protect,root data" : "local,noexec,journaled,noatime,nobrowse", ...(mountpoint === "/" ? { readOnly: true } : !mountpoint.endsWith("Data") && { noexec: true }) })),
            { source: "devfs", mountpoint: "/dev", fstype: "devfs", options: "local,nobrowse", pseudo: true }, { source: "map auto_home", mountpoint: "/System/Volumes/Data/home", fstype: "autofs", options: "automounted,nobrowse", pseudo: true },
        ],
        fstab: [],
    }),
    "net-darwin list_listeners": listening,
    "net-darwin list_connections": connected,
};
