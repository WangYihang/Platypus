// What a report on a host has: the same answers that the pages get, put together.

import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import type { Host } from "../world/host";
import { managerOf, packagesOf } from "../world/packages";
import { now } from "../world/time";
import { collectedAt } from "./audits";
import { current } from "./alerts";
import { factsOf } from "./compare";
import { variablesOf } from "./environment";
import { SHELLS, typedOn } from "./history";
import { joined } from "./hosts";
import { masked } from "./project_settings";
import { scannedAt } from "./scans";
import { P, serve, SERVER } from "./server";

type Name = api.ReportSection["section"];

const SECTIONS: Record<Name, [title: string, secrets?: boolean]> = {
    findings: ["Security findings"], alerts: ["Alerts"], config: ["Secrets in configuration files"], ssh: ["SSH", true], logins: ["Logins"], autostart: ["Autostart", true], containers: ["Containers", true],
    environment: ["Environment variables", true], history: ["Command history", true], processes: ["Processes", true], listeners: ["Listening ports"], services: ["Services"], packages: ["Packages"],
};

const TIMES: Partial<Record<Name, (h: Host) => number>> = { ...scannedAt, alerts: now };

/** What is only looked at on Linux, and what no mac collects. */
const LINUX_ONLY = new Set<Name>(["ssh", "logins", "autostart", "containers"]);

function stateOf(h: Host, name: Name, chosen: boolean): Pick<api.ReportSection, "state" | "collected_at_unix"> {
    if (!chosen) return { state: "left_out" };
    if (!h.linux && (LINUX_ONLY.has(name) || (name === "config" && h.os === "windows"))) return { state: "not_collected" };
    return { state: "included", collected_at_unix: (TIMES[name] ?? collectedAt)(h) };
}

export function sectionsOf(h: Host, chosen?: string[]): api.ReportSection[] {
    return Object.entries(SECTIONS).map(([name, [title, secrets]]) => ({
        section: name as Name, title, ...stateOf(h, name as Name, !chosen || chosen.includes(name)), ...(secrets && { secrets }),
    }));
}

const list = <T>(items: T[], order = ""): { items: T[]; order: string; total: number } => ({ items, order, total: items.length });
const uses = <T>(all: T[], key: (item: T) => string) => [...Map.groupBy(all, key).values()];

async function asker(h: Host) {
    const { routes } = await import("./routes");
    const answer = serve(routes);
    return async <T>(path: string): Promise<T> => (await answer(`${SERVER}${P.replace(":project", h.project.id)}/hosts/${h.id}/${path}`)).json() as Promise<T>;
}

function environment(h: Host, values: boolean): api.ReportEnvVar[] {
    return uses(variablesOf(h), (v) => `${v.name}${values ? `\n${masked(v.name, v.value)}` : ""}`).map((all) => ({ name: all[0]!.name, processes: all.filter((v) => v.source === "process").length, files: all.filter((v) => v.source === "file").length, ...(values && { value: masked(all[0]!.name, all[0]!.value) }) })).sort((a, b) => (a.name < b.name ? -1 : 1));
}

export interface Options {
    sections?: string[];
    commands: boolean;
    values: boolean;
}

export async function reportOn(h: Host, { sections: chosen, commands, values }: Options, who = world.visitor, at = now()): Promise<api.HostReport> {
    const ask = await asker(h);
    const [scan, audit, ssh, keys, logins, autostart, containers] = await Promise.all([
        ask<api.ScanResponse>("security-scan"), ask<api.AuditResponse>("config-audit"), ask<api.HostSSHAudit>("ssh-audit"), ask<api.HostSSHKeys>("ssh-keys"), ask<api.AuthEventsSummary>("auth-events/summary"), ask<api.HostAutostartEntries>("autostart/entries?limit=500"), ask<api.HostContainerList>("containers/list"),
    ]);
    const typed = typedOn(h).filter((t) => (t.occurred_at_unix ?? 0) <= at);
    const { listeners } = await import("./listeners");
    const all: Partial<api.HostReport> = {
        findings: { ...list(scan.findings.map((f) => ({ category: f.category, check_id: f.finding_id, description: f.description, evidence: f.evidence, remediation: f.remediation, severity: f.severity, title: f.title })), "the worst first"), counts: scan.severity_counts },
        alerts: list(current(h.project.id).filter((a) => a.host_id === h.id && a.state !== "resolved" && a.opened_at_ms <= at * 1000), "the newest first"),
        config: list(audit.leaks.map(({ category, location, remediation, risk, title }) => ({ category, location, remediation, risk, title }))),
        ...(h.linux && { ssh: {
            version: ssh.config!.sshd.version ?? undefined, keys: list(keys.keys), settings: list((ssh.config!.effective.settings ?? []).map(({ keyword, value }) => ({ keyword, value }))),
            accounts: list(ssh.accounts.map((a) => ({ user: a.user, uid: a.uid ?? undefined, shell: a.shell, login_shell: true, authorized_keys: a.authorized_keys, private_keys: 0 }))),
        } }),
        logins,
        autostart: list(autostart.entries.map((e) => ({ kind: e.kind, name: e.name, path: e.path, line: e.line, trigger: e.trigger, schedule: e.schedule, user: e.user, enabled: e.enabled, flags: e.flags?.map((f) => f.flag), ...(commands && { commands: e.commands }) }))),
        containers: {
            ...list(containers.containers.map((c) => ({ name: c.name, image: c.image, runtime: c.runtime, state: c.state, user: c.user, privileged: false, ports: c.ports?.map((p) => `${p.host_ip}:${p.host_port}->${p.container_port}/tcp`), ...(commands && { command: c.command }) }))),
            images: new Set(containers.containers.map((c) => c.image)).size,
        },
        environment: list(environment(h, values), "by name"),
        history: {
            users: list(uses(typed, (t) => t.username!).map((of) => ({ username: of[0]!.username!, shell: SHELLS[h.os], commands: of.length, last_unix: of[0]!.occurred_at_unix }))),
            ...(commands && { recent: { ...list(typed.slice(0, 50).map((t) => ({ command: t.command, shell: SHELLS[h.os], username: t.username!, at_unix: t.occurred_at_unix })), "the newest first"), total: typed.length } }),
        },
        processes: list(uses(h.processes(), (p) => `${p.name} ${p.user} ${commands ? p.command : ""}`).map((of) => ({ name: of[0]!.name, user: of[0]!.user, count: of.length, ...(commands && { command: of[0]!.command }) }))),
        listeners: list(listeners(h).map((l) => ({ name: `${l.protocol}/${l.port}`, value: l.address }))),
        services: list(h.services.map((s) => ({ name: s.name, value: `loaded, ${s.state}` }))),
        packages: { ...list(packagesOf(h).map((p) => ({ name: p.name, value: p.version }))), source: managerOf(h) },
    };
    // Of an earlier day: what was collected is as much older.
    const sections = sectionsOf(h, chosen).map((s) => ({ ...s, ...(s.collected_at_unix && { collected_at_unix: s.collected_at_unix - (now() - at) }) }));
    const included = Object.fromEntries(sections.filter((s) => s.state === "included").map((s) => [s.section, all[s.section]]));
    return {
        ...included, commands, values, sections, generated_at_unix: at, generated_by: who.name, masked_values: values ? variablesOf(h).filter((v) => masked(v.name) !== "").length : 0, redaction: "none", schema_version: 1,
        host: {
            id: h.id, hostname: h.facts.name, online: h.online, project: h.project.name, project_id: h.project.id, tags: h.tags, note: h.note, facts: factsOf(h).filter((f) => f.value).map(({ name, value }) => ({ name, value })),
            boot_time_unix: h.facts.bootedAt, first_seen_at_unix: joined(h), last_seen_at_unix: h.lastSeen() - (now() - at),
        },
    };
}
