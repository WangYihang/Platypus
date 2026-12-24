import type * as api from "@/lib/api/schema.gen";

import { UIDS } from "../world/base";
import { textOf } from "../world/files";
import type { Host } from "../world/host";
import { PROJECT } from "../world/world";
import { collected } from "./audits";
import { type Found, countSeverities, finding } from "./findings";
import { has, lets, page } from "./pages";
import { HOST, type Routes, hostOf } from "./server";

type Entry = api.AutostartEntry;

const linesOf = (h: Host, path: string) => {
    const node = h.files.find(path);
    return node?.kind === "file" ? textOf(node).split("\n") : [];
};

/** What starts by itself: read from the services and from the files as they are. */
export function entriesOf(h: Host): Entry[] {
    const entry = (path: string, more: Pick<Entry, "kind" | "name" | "trigger"> & Partial<Entry>): Omit<Entry, "seq"> => {
        const node = h.files.find(path);
        const uid = UIDS[node?.owner ?? "root"] ?? 0;
        return { path, user: "root", scope: "system", enabled: true, commands: [], mode: node?.mode ?? 0o644, size: node?.kind === "file" ? node.size : 412, mtime_unix: node?.mtime ?? h.facts.installedAt + 611, uid, gid: uid, flags: [], ...more };
    };
    const units = h.services.map((s) => {
        const own = `/etc/systemd/system/${s.name}`;
        const command = s.program?.command ?? linesOf(h, own).find((l) => l.startsWith("ExecStart="))?.slice(10) ?? "";
        return entry(h.files.find(own) ? own : `/usr/lib/systemd/system/${s.name}`, { kind: "systemd", name: s.name, trigger: s.job ? "timer" : "boot", commands: [{ directive: "ExecStart", command }] });
    });
    const timers = [...(h.files.find("/etc/systemd/system") ? h.files.walk("/etc/systemd/system") : [])].map(([path]) => path).filter((p) => p.endsWith(".timer")).map((path) =>
        entry(path, { kind: "systemd", name: path.split("/").pop()!, trigger: "schedule", schedule: linesOf(h, path).find((l) => l.startsWith("OnCalendar=")) }));
    const cron = linesOf(h, "/etc/crontab").flatMap((text, i) => {
        const [, schedule, user, command] = /^((?:\S+\s+){4}\S+)\s+(\w+)\s+(.+)$/.exec(text) ?? [];
        return schedule && user && command && !text.startsWith("#") ? [entry("/etc/crontab", { kind: "cron", name: command.split(" ").slice(0, 2).join(" "), trigger: "schedule", schedule, user, line: i + 1, commands: [{ directive: "", command }] })] : [];
    });
    const sudo = [...h.files.walk("/etc/sudoers.d")].flatMap(([path]) => linesOf(h, path).flatMap((text, i) => {
        const [, user, command] = /^(\w+)\s+(.*NOPASSWD:.*)$/.exec(text) ?? [];
        if (!user || !command) return [];
        const flag = /NOPASSWD:\s*ALL/.test(command) ? ({ flag: "sudo_all_without_password", severity: "medium" } as const) : ({ flag: "sudo_command_without_password", severity: "low" } as const);
        return [entry(path, { kind: "sudo", name: user, trigger: "sudo", user, line: i + 1, commands: [{ directive: "", command }], flags: [flag] })];
    }));
    const shells = ["root", "ada", "deploy"].flatMap((user) => {
        const path = `${user === "root" ? "/root" : `/home/${user}`}/.bashrc`;
        return h.files.find(path) ? [entry(path, { kind: "shell", name: ".bashrc", trigger: "login", scope: "user", user })] : [];
    });
    return [...cron, ...units, ...timers, ...sudo, ...shells].map((e, i) => ({ ...e, seq: i + 1 }));
}

const found = (h: Host): Found[] =>
    [...Map.groupBy(entriesOf(h).filter((e) => e.flags?.length), (e) => e.flags![0]!.flag)].map(([flag, all]) => ({ id: `autostart.${flag}`, severity: all[0]!.flags![0]!.severity, evidence: all.map((e) => `${e.path}:${e.line}`).join(", ") }));

async function summary(h: Host): Promise<api.HostAutostart> {
    const all = entriesOf(h);
    const kinds = Object.fromEntries([...Map.groupBy(all, (e) => e.kind)].map(([kind, of]) => [kind, of.length]));
    return {
        ...collected(h), project_id: PROJECT, policy_mode: "full", entries_total: all.length, kinds, users: [...new Set(all.map((e) => e.user))].sort(), counts: { systemd_units_not_started: 38 + (h.seed % 5) * 3 }, warnings: [],
        findings: await Promise.all(found(h).map(finding)),
    };
}

export const autostartRoutes: Routes = {
    [`GET ${HOST}/autostart`]: (c) => summary(hostOf(c)),
    [`GET ${HOST}/autostart/entries`]: (c): api.HostAutostartEntries => {
        const { query } = c;
        const all = entriesOf(hostOf(c)).filter((e) =>
            has(query, e.name, e.path, ...e.commands.map((x) => x.command)) && lets(query, "kind", e.kind) && lets(query, "scope", e.scope) && lets(query, "user", e.user) && lets(query, "flag", ...e.flags!.map((f) => f.flag)) && (!query.has("flagged") || e.flags!.length > 0));
        const { items, ...more } = page(all, query);
        return { ...collected(hostOf(c)), entries: items, ...more, commands_searched: true, redaction: "none" };
    },
    [`POST ${HOST}/autostart/refresh`]: (c) => ({ ...collected(hostOf(c)), entries: entriesOf(hostOf(c)).length, findings: countSeverities(found(hostOf(c))) }),
};
