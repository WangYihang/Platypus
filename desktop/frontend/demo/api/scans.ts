// The security scan and the audit of configuration files: both are asked for, and each
// answer is kept. They differ in their words, not in what they do.

import type * as api from "@/lib/api/schema.gen";
import type { Severity } from "@/lib/api";

import { textOf } from "../world/files";
import type { Host } from "../world/host";
import { changed } from "../world/changes";
import { world } from "../world/current";
import { hash } from "../world/random";
import { DAY, HOUR, OPENED, now } from "../world/time";
import { PASSWORD, SMB1 } from "../world/systems/windows";
import { fleet, hostsIn } from "../world/world";
import { addTask, pastTask } from "./bulk_tasks";
import { type Found, bySeverity, countSeverities, textsOf } from "./findings";
import { MDS, openToMDS } from "./hardware";
import { has, lets, page } from "./pages";
import { HOST, P, type Call, type Routes, Refusal, hostOf, liveHost, notFound } from "./server";
import { sshSetting } from "./ssh";

interface Hit extends Found {
    check: string;
    /** Since when it is so, for the scans of before. */
    since?: number;
}

interface Scan {
    id: string;
    at: number;
    took: number;
    hits: Hit[];
}

const SCAN_CHECKS = ["fs.path_writable", "fs.suid_outliers", "integrity.hidden_module", "integrity.hidden_process", "integrity.mount_over_process", "kernel.mitigations", "kernel.version", "ssh.config", "ssh.private_keys", "sysctl.posture"];
const DARWIN_SKIPS = ["integrity.hidden_module", "integrity.hidden_process", "integrity.mount_over_process", "kernel.mitigations", "kernel.version", "sysctl.posture"];
const WINDOWS_CHECKS = ["administrators", "autologon", "bitlocker", "defender", "firewall", "guest", "rdp", "smb1", "uac"].map((name) => `windows.${name}`);
const checksFor = (h: Host) => (h.os === "windows" ? WINDOWS_CHECKS : SCAN_CHECKS);
/** What cannot be looked at on this system or this machine. */
const skippedOn = (h: Host) => ({ linux: [], darwin: DARWIN_SKIPS, windows: ["windows.bitlocker"] })[h.os] as string[];
const AUDITORS = ["cloud.aws", "db.config", "env.process", "shell.history", "webapp.config"];
const CATEGORIES: Record<string, string> = { fs: "filesystem", db: "database" };
const OF_WINDOWS: Record<string, string> = { ...Object.fromEntries(["administrators", "autologon", "guest"].map((c) => [c, "accounts"])), ...Object.fromEntries(["firewall", "rdp", "smb1"].map((c) => [c, "network"])) };
function categoryOf(check: string): string {
    const [group = "", name = ""] = check.split(".");
    return group === "windows" ? (OF_WINDOWS[name] ?? "system") : (CATEGORIES[group] ?? group);
}

const sysctl = (key: string, value: number, severity: Severity): Hit => ({ id: `sysctl.${key}`, check: "sysctl.posture", severity, evidence: `${key} = ${value}` });

function insecure(h: Host): Hit[] {
    if (h.os === "windows") return [
        ...(h.settings.has(PASSWORD) ? [{ id: "windows.autologon.password", check: "windows.autologon", severity: "high" as const, evidence: `DefaultPassword is set (its value was not collected), AutoAdminLogon = ${h.settings.get("AutoAdminLogon")}` }] : []),
        ...(h.settings.get(SMB1) === "True" ? [{ id: "windows.smb1.server_on", check: "windows.smb1", severity: "medium" as const, evidence: "srv.sys is installed, SMB1 = 1" }] : []),
    ];
    if (!h.linux) return [];
    const { platform } = h.facts.system;
    const hits: Hit[] = [];
    if (!h.facts.hardened) hits.push(sysctl("kernel.kptr_restrict", platform === "debian" ? 0 : 1, "medium"));
    if (!h.facts.hardened) hits.push(sysctl("net.ipv4.conf.all.send_redirects", 1, "low"));
    if (h.rpm) hits.push(sysctl("kernel.dmesg_restrict", 0, "low"));
    if (sshSetting(h, "passwordauthentication") === "yes") hits.push({ id: "ssh.password_authentication", check: "ssh.config", severity: "medium", evidence: "/etc/ssh/sshd_config: PasswordAuthentication yes", since: h.facts.passwordsSince });
    if (openToMDS(h)) hits.push({ id: "kernel.mitigations.mds", check: "kernel.mitigations", severity: "high", evidence: `/sys/devices/system/cpu/vulnerabilities/mds = ${MDS}` });
    return hits;
}

/** A password in the address of a database, for as long as the compose file has it. */
function leaks(h: Host): Hit[] {
    return [...new Set(h.containers.map((c) => `${c.folder}/compose.yaml`))].flatMap((path): Hit[] => {
        const file = h.files.find(path);
        if (file?.kind !== "file") return [];
        const line = textOf(file).split("\n").findIndex((l) => /\/\/\w+:[^@]+@/.test(l));
        return line < 0 ? [] : [{ id: "webapp.config.gitleaks.basic-auth-url", check: "webapp.config", severity: "high", evidence: `${path}:${line + 1}`, since: h.facts.deployed?.at }];
    });
}

/** Scans of one kind, the newest first: one each night, and those that somebody asks for. */
function kept(name: string, find: (h: Host) => Hit[]) {
    const scan = (h: Host, at: number, hits: Hit[]): Scan => ({ id: `${name}-${h.facts.name}-${at}`, at, took: Math.round(700 + 2100 * hash(h.seed, at)), hits: hits.sort(bySeverity) });
    const scans = new Map(fleet.map((h) => {
        const last = Math.min(h.lastSeen(), OPENED) - Math.floor((0.4 + 5 * hash(h.seed, 71, name.length)) * HOUR);
        const hits = find(h);
        const all = [0, 1, 2, 3, 4, 5, 6].map((n) => last - n * DAY - Math.floor(hash(h.seed, 72, n, name.length) * 240));
        return [h.id, all.map((at) => scan(h, at, hits.filter((f) => (f.since ?? 0) <= at)))];
    }));
    const of = (h: Host) => scans.get(h.id)!;
    return {
        of,
        again: (h: Host) => {
            of(h).unshift(scan(h, now(), find(h)));
            return of(h)[0]!;
        },
        asked: (c: Call, id: string | null) => {
            const one = id ? of(hostOf(c)).find((s) => s.id === id) : of(hostOf(c))[0];
            if (!one) throw notFound("scan");
            return one;
        },
    };
}

const security = kept("scan", insecure);
const config = kept("audit", leaks);

export const scannedAt = { findings: (h: Host) => security.of(h)[0]!.at, config: (h: Host) => config.of(h)[0]!.at };
export const latestFindings = (h: Host): (Found & { since?: number })[] => security.of(h)[0]!.hits;

const REFERENCES = ["https://www.kernel.org/doc/html/latest/admin-guide/sysctl/index.html"];

const findingOf = async (h: Host, { at, id }: Scan, hit: Hit): Promise<api.FindingResponse> => ({
    id: `${id}-${hit.id}`, finding_id: hit.id, check_id: hit.check, category: categoryOf(hit.check), severity: hit.severity, evidence: hit.evidence, host_id: h.id, host_name: h.facts.name, scanned_at_unix: at,
    references: hit.check === "sysctl.posture" ? REFERENCES : [], ...(await textsOf(hit.id)),
});

const checksOf = ({ hits, took }: Scan, ids: string[], count: string, skipped: string[] = []) =>
    ids.map((id, i) => ({ id, category: categoryOf(id), status: skipped.includes(id) ? "skipped" : "ok", elapsed_ms: Math.round((took / ids.length) * (0.3 + 1.4 * hash(took, i))), [count]: hits.filter((f) => f.check === id).length, ...(count === "leak_count" && { coverage: { complete: true } }) }));

const scanView = async (h: Host, s: Scan): Promise<api.ScanResponse> => ({
    id: s.id, host_id: h.id, project_id: h.project.id, started_at_unix: s.at, elapsed_ms: s.took, severity_counts: countSeverities(s.hits), checks: checksOf(s, checksFor(h), "finding_count", skippedOn(h)), findings: await Promise.all(s.hits.map((f) => findingOf(h, s, f))),
});

const risks = (s: Scan): api.RiskCounts => ({ high: s.hits.length, medium: 0, low: 0, info: 0 });

const auditView = async (h: Host, s: Scan): Promise<api.AuditResponse> => ({
    id: s.id, host_id: h.id, project_id: h.project.id, started_at_unix: s.at, elapsed_ms: s.took, risk_counts: risks(s), auditors: checksOf(s, AUDITORS, "leak_count"),
    leaks: await Promise.all(s.hits.map(async (f): Promise<api.LeakResponse> => ({
        id: `${s.id}-${f.id}`, leak_id: f.id, auditor_id: f.check, category: categoryOf(f.check), risk: "high", location: f.evidence, match: "post…", pattern: "basic-auth-url", host_id: h.id, scanned_at_unix: s.at, ...(await textsOf(f.id)),
    }))),
});

const available = async (ids: string[]) => {
    const { check } = (await import("../../../../scripts/finding_texts/english.json")).default;
    return ids.map((id): api.AvailableCheckResponse => ({ id, category: categoryOf(id), applicable: true, ...(check as Record<string, { title: string; description: string }>)[id] }));
};

const newest = (project?: string) => hostsIn(project).map((h) => ({ h, scan: security.of(h)[0]! }));

function summary(project?: string): api.FindingsSummary {
    const bad = newest(project).flatMap(({ h, scan }) => scan.hits.filter((f) => ["critical", "high"].includes(f.severity)).map((f) => ({ host: h.id, ...f })));
    const { critical, high } = countSeverities(bad);
    return {
        critical, high, hosts: new Set(bad.map((f) => f.host)).size, scanned_hosts: hostsIn(project).length,
        categories: [...Map.groupBy(bad, (f) => categoryOf(f.check))].map(([category, all]) => ({ category, count: all.length })),
    };
}

async function findings({ at, query }: Call): Promise<api.FindingsPageResponse> {
    const all = await Promise.all(newest(at.project).flatMap(({ h, scan }) => scan.hits.map((f) => findingOf(h, scan, f))));
    const ids = (query.get("finding_id") ?? "").split(",");
    const found = all.filter((f) => lets(query, "severity", f.severity) && lets(query, "category", f.category) && lets(query, "host_id", f.host_id) && (has(query, f.title, f.evidence, f.host_name, f.finding_id) || ids.includes(f.finding_id)));
    const { items, ...more } = page(found.sort(bySeverity), query);
    return { findings: items, ...more };
}

/** A scan takes a while: its job runs until then, and only then its result is there. */
const TAKES = 6;
const jobs: api.ResumableJobResponse[] = [];

function startScan(plugin: string, method: string, again: (h: Host) => unknown) {
    return async (c: Call): Promise<api.ResumableJobResponse> => {
        const h = liveHost(c);
        const at = now() * 1000;
        const request = c.body ? await c.json<Record<string, unknown>>() : {};
        if (jobs.some((j) => j.host_id === h.id && j.method === method && j.state === "running")) throw new Refusal(409, "already_running", "a scan runs already");
        const job: api.ResumableJobResponse = {
            id: `${method}-${h.id}-${at}`, project_id: h.project.id, host_id: h.id, agent_id: h.agentID, plugin_id: plugin, method, request, state: "running",
            progress: { done: 0, total: 0 }, segments: 0, pause_ms: 5000, created_at_ms: at, updated_at_ms: at, next_run_at_ms: at,
        };
        jobs.unshift(job);
        addTask(world.visitor, [h], {
            id: job.id, kind: method as "security_scan" | "config_audit", title: "", request,
            work: async (_h, _request, row) => {
                for (let done = 0; done < TAKES; done++) {
                    row.job = { done, total: TAKES };
                    changed();
                    await new Promise((r) => setTimeout(r, 1000));
                    if (row.state !== "running") {
                        Object.assign(job, { state: "cancelled", finished_at_ms: now() * 1000 });
                        return {};
                    }
                }
                again(h);
                Object.assign(job, { state: "done", segments: 1, finished_at_ms: now() * 1000 });
                return { state: "succeeded" };
            },
        });
        return job;
    };
}

// The latest of one host was asked for by hand.
for (const project of world.projects) {
    const h = hostsIn(project.id).find((x) => x.linux);
    for (const [kind, scans] of [["security_scan", security], ["config_audit", config]] as const) {
        if (h) pastTask(world.visitor, scans.of(h)[0]!.at, [h], { kind, title: "", request: {}, work: async () => ({ state: "succeeded" }) });
    }
}

export const scanRoutes: Routes = {
    [`GET ${P}/resumable-jobs`]: ({ query }) => ({ jobs: jobs.filter((j) => j.agent_id === query.get("agent_id") && j.method === query.get("method")) }),
    [`GET ${P}/resumable-job-schedules`]: () => ({ schedules: [] }),
    [`GET ${P}/security-findings/summary`]: ({ at }) => summary(at.project),
    [`GET ${P}/security-findings`]: findings,
    [`GET ${HOST}/security-checks`]: async (c) => ({ checks: await available(checksFor(liveHost(c))) }),
    [`GET ${HOST}/security-scan`]: (c) => scanView(hostOf(c), security.asked(c, c.query.get("scan_id"))),
    [`POST ${HOST}/security-scan`]: startScan("com.platypus.sys-security", "security_scan", security.again),
    [`GET ${HOST}/security-scans`]: (c) => ({ scans: security.of(hostOf(c)).map((s): api.ScanSummaryResponse => ({ id: s.id, started_at_unix: s.at, elapsed_ms: s.took, severity_counts: countSeverities(s.hits) })) }),
    [`GET ${HOST}/config-auditors`]: async (c) => (liveHost(c), { auditors: await available(AUDITORS) }),
    [`GET ${HOST}/config-audit`]: (c) => auditView(hostOf(c), config.asked(c, c.query.get("audit_id"))),
    [`POST ${HOST}/config-audit`]: startScan("com.platypus.sys-config-audit", "config_audit", config.again),
    [`GET ${HOST}/config-audits`]: (c) => ({ audits: config.of(hostOf(c)).map((s): api.AuditSummaryResponse => ({ id: s.id, started_at_unix: s.at, elapsed_ms: s.took, risk_counts: risks(s) })) }),
};
