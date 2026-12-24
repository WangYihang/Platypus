import type * as api from "@/lib/api/schema.gen";

import { textOf } from "../world/files";
import type { Host } from "../world/host";
import { installedKernels, pending, waitsForRestart } from "../world/packages";
import { AUTOMATIC, sourcesOf } from "../world/sources";
import { pendingOn } from "../world/systems/windows";
import { midnight } from "../world/host_clock";
import { hash } from "../world/random";
import { HOUR, now } from "../world/time";
import { type Audit, auditRoutes } from "./audits";
import { HOST, type Routes, hostOf, liveHost } from "./server";

type Item = api.PackageauditItem;

const checked = new Map<string, api.PackageFileCheck>();

/** The lists are read each morning, at another minute on each host. */
function refreshed(h: Host): number {
    const time = 6 * HOUR + 1200 + Math.floor(hash(h.seed, 96) * 3400);
    return midnight(h.lastSeen() - time) + time;
}

function automatic(h: Host): api.Automatic {
    const file = h.files.find(AUTOMATIC);
    const settings = file?.kind === "file" ? [...textOf(file).matchAll(/^(\S+) "(.*)";$/gm)].map(([, name = "", value = ""]) => ({ name, value, path: AUTOMATIC })) : [];
    const on = (name: string) => settings.some((s) => s.name.endsWith(name) && s.value === "1");
    return { settings, state: on("Unattended-Upgrade") ? "on" : on("Update-Package-Lists") ? "lists_only" : "off" };
}

function restart(h: Host): api.Restart {
    const needed = waitsForRestart(h);
    return {
        state: needed ? "needed" : "not_needed", running: h.facts.system.kernel, newest: installedKernels(h).at(-1),
        reason: needed ? "A newer kernel is installed than the one that runs." : "The newest installed kernel runs. Services may still use old libraries.",
    };
}

const flagged = (when: boolean, flag: string, severity: api.AuditFlag["severity"]): api.AuditFlag[] => (when ? [{ flag, severity }] : []);

/** Windows has no lists of packages: it asks for updates by itself, and the rest is one of them. */
function ofWindows(h: Host): Item[] {
    const { version } = h.facts.system;
    const waits = pendingOn(h);
    const count = waits ? 1 : 0;
    const policy = "HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\WindowsUpdate\\AU";
    return [
        { type: "updates", updates: { manager: "windows", total: count, listed: count, security: "known", security_total: count, refreshed_unix: refreshed(h), installed_unix: h.facts.bootedAt - 1311 }, flags: flagged(!!waits, "security_updates_pending", "medium") },
        // It loads them, and somebody has to install them.
        { type: "automatic_updates", automatic_updates: { state: "lists_only", settings: [{ name: "NotificationLevel", value: "3" }, { name: "AUOptions", value: "3", path: policy }, { name: "wuauserv.Start", value: "3" }] }, flags: [] },
        { type: "restart", restart: { state: "not_needed", running: `Windows ${version.split(" ")[0]}`, reason: "Windows does not wait for a restart." }, flags: [] },
        ...(waits ? [{ type: "update" as const, update: { name: waits.title, available: "", advisory: waits.kb, repository: "Windows Update", security: "yes" as const, severity: "Critical" }, flags: flagged(true, "security_updates_pending", "medium") }] : []),
    ];
}

function itemsOf(h: Host): Item[] {
    if (h.os === "windows") return ofWindows(h);
    const manager = h.rpm ? "dnf" : "apt";
    const newer = pending(h);
    const holes = newer.filter((p) => p.security).length;
    const again = restart(h);
    const files = checked.get(h.id);
    const sources = sourcesOf(h);
    const silent = h.facts.system.distribution?.silent;
    return [
        { type: "updates", updates: { manager, total: newer.length, listed: newer.length, refreshed_unix: refreshed(h), ...(silent ? { security: "not_known", security_reason: "the repositories have no advisories for these updates", not_marked: newer.length } : { security: "known", security_total: holes }) }, flags: flagged(holes > 0, "security_updates_pending", "medium") },
        { type: "automatic_updates", automatic_updates: automatic(h), flags: [] },
        { type: "restart", restart: again, flags: flagged(again.state === "needed", "restart_needed", "medium") },
        ...newer.map((p): Item => ({ type: "update", update: { name: p.name, arch: p.arch, installed: p.version, available: p.next!, repository: p.from, security: silent ? "not_marked" : p.security ? "yes" : "no" }, flags: flagged(p.security, "security_updates_pending", "medium") })),
        ...sources.map((s): Item => {
            const plain = s.url.startsWith("http:");
            return { type: "repository", repository: { manager, name: s.name, urls: [s.url], urls_total: 1, plain_http: plain, enabled: true, signed: "yes", keys: [s.key.path], login: false, path: s.path, line: s.line }, flags: flagged(plain, "repository_over_http", "low") };
        }),
        ...[...new Set(sources.map((s) => s.key))].map((k): Item => ({ type: "key", key: { manager, ...k, all_repositories: false }, flags: [] })),
        ...(files ? [{ type: "file_check" as const, file_check: files, flags: [] }] : []),
    ];
}

function evidence({ updates, restart: again, repository }: Item): string {
    if (updates) return `${updates.security_total} security updates`;
    if (again) return `${again.newest} is installed, ${again.running} runs`;
    return repository ? `${repository.path}:${repository.line} ${repository.urls?.[0]}` : "";
}

export const packageAudit: Audit<Item & { user?: string }> = { name: "package_audit", path: "package-audit", list: "items", items: itemsOf, type: (i) => i.type, evidence };

export const packageAuditRoutes: Routes = {
    ...auditRoutes(packageAudit),
    [`POST ${HOST}/package-audit/check-files`]: (c) => {
        const h = liveHost(c);
        const found = { manager: h.rpm ? "rpm" : "dpkg", checked_at_unix: now(), changed_total: 0, not_read: 0 };
        checked.set(hostOf(c).id, found);
        return found;
    },
};
