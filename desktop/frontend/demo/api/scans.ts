// The security scan and the audit of configuration files: both are asked for, and each
// answer is kept. They differ in their words, not in what they do.

import type * as api from "@/lib/api/schema.gen";
import type { Severity } from "@/lib/api";

import { textOf } from "../world/files";
import type { Host } from "../world/host";
import { hash } from "../world/random";
import { DATABASE_URL } from "../world/roles";
import { DEPLOYED_API, PASSWORDS_ALLOWED } from "../world/story";
import { DAY, HOUR, OPENED, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { type Found, bySeverity, countSeverities, textsOf } from "./findings";
import { MDS, openToMDS } from "./hardware";
import { has, lets, page } from "./pages";
import { HOST, P, type Call, type Routes, hostOf, liveHost, notFound } from "./server";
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
const AUDITORS = ["cloud.aws", "db.config", "env.process", "shell.history", "webapp.config"];
const CATEGORIES: Record<string, string> = { fs: "filesystem", db: "database" };
const categoryOf = (check: string) => CATEGORIES[check.split(".")[0]!] ?? check.split(".")[0]!;

const sysctl = (key: string, value: number, severity: Severity): Hit => ({ id: `sysctl.${key}`, check: "sysctl.posture", severity, evidence: `${key} = ${value}` });

function insecure(h: Host): Hit[] {
    const { platform } = h.facts.system;
    const hits: Hit[] = [];
    // The servers of the shop were hardened by hand, the others are as they came.
    if (h.facts.env !== "prod") hits.push(sysctl("kernel.kptr_restrict", platform === "debian" ? 0 : 1, "medium"));
    if (h.facts.env !== "prod" || h.facts.role === "queue") hits.push(sysctl("net.ipv4.conf.all.send_redirects", 1, "low"));
    if (platform === "rocky") hits.push(sysctl("kernel.dmesg_restrict", 0, "low"));
    if (sshSetting(h, "passwordauthentication") === "yes") hits.push({ id: "ssh.password_authentication", check: "ssh.config", severity: "medium", evidence: "/etc/ssh/sshd_config: PasswordAuthentication yes", since: h.facts.role === "mail" ? PASSWORDS_ALLOWED : undefined });
    if (openToMDS(h)) hits.push({ id: "kernel.mitigations.mds", check: "kernel.mitigations", severity: "high", evidence: `/sys/devices/system/cpu/vulnerabilities/mds = ${MDS}` });
    return hits;
}

/** The password in the compose file, for as long as it is there. */
function leaks(h: Host): Hit[] {
    const path = "/srv/api/compose.yaml";
    const file = h.files.find(path);
    if (file?.kind !== "file") return [];
    const line = textOf(file).split("\n").findIndex((l) => l.includes(DATABASE_URL));
    return line < 0 ? [] : [{ id: "webapp.config.gitleaks.basic-auth-url", check: "webapp.config", severity: "high", evidence: `${path}:${line + 1}`, since: DEPLOYED_API }];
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

const checksOf = ({ hits, took }: Scan, ids: string[], count: string) =>
    ids.map((id, i) => ({ id, category: categoryOf(id), status: "ok", elapsed_ms: Math.round((took / ids.length) * (0.3 + 1.4 * hash(took, i))), [count]: hits.filter((f) => f.check === id).length, ...(count === "leak_count" && { coverage: { complete: true } }) }));

const scanView = async (h: Host, s: Scan): Promise<api.ScanResponse> => ({
    id: s.id, host_id: h.id, project_id: PROJECT, started_at_unix: s.at, elapsed_ms: s.took, severity_counts: countSeverities(s.hits), checks: checksOf(s, SCAN_CHECKS, "finding_count"), findings: await Promise.all(s.hits.map((f) => findingOf(h, s, f))),
});

const risks = (s: Scan): api.RiskCounts => ({ high: s.hits.length, medium: 0, low: 0, info: 0 });

const auditView = async (h: Host, s: Scan): Promise<api.AuditResponse> => ({
    id: s.id, host_id: h.id, project_id: PROJECT, started_at_unix: s.at, elapsed_ms: s.took, risk_counts: risks(s), auditors: checksOf(s, AUDITORS, "leak_count"),
    leaks: await Promise.all(s.hits.map(async (f): Promise<api.LeakResponse> => ({
        id: `${s.id}-${f.id}`, leak_id: f.id, auditor_id: f.check, category: categoryOf(f.check), risk: "high", location: f.evidence, match: "post…shop", pattern: "basic-auth-url", host_id: h.id, scanned_at_unix: s.at, ...(await textsOf(f.id)),
    }))),
});

const available = async (ids: string[]) => {
    const { check } = (await import("../../../../scripts/finding_texts/english.json")).default;
    return ids.map((id): api.AvailableCheckResponse => ({ id, category: categoryOf(id), applicable: true, ...(check as Record<string, { title: string; description: string }>)[id] }));
};

const newest = () => fleet.map((h) => ({ h, scan: security.of(h)[0]! }));

function summary(): api.FindingsSummary {
    const bad = newest().flatMap(({ h, scan }) => scan.hits.filter((f) => ["critical", "high"].includes(f.severity)).map((f) => ({ host: h.id, ...f })));
    const { critical, high } = countSeverities(bad);
    return {
        critical, high, hosts: new Set(bad.map((f) => f.host)).size, scanned_hosts: fleet.length,
        categories: [...Map.groupBy(bad, (f) => categoryOf(f.check))].map(([category, all]) => ({ category, count: all.length })),
    };
}

async function findings(query: URLSearchParams): Promise<api.FindingsPageResponse> {
    const all = await Promise.all(newest().flatMap(({ h, scan }) => scan.hits.map((f) => findingOf(h, scan, f))));
    const ids = (query.get("finding_id") ?? "").split(",");
    const found = all.filter((f) => lets(query, "severity", f.severity) && lets(query, "category", f.category) && lets(query, "host_id", f.host_id) && (has(query, f.title, f.evidence, f.host_name, f.finding_id) || ids.includes(f.finding_id)));
    const { items, ...more } = page(found.sort(bySeverity), query);
    return { findings: items, ...more };
}

export const scanRoutes: Routes = {
    [`GET ${P}/resumable-jobs`]: () => ({ jobs: [] }),
    [`GET ${P}/resumable-job-schedules`]: () => ({ schedules: [] }),
    [`GET ${P}/security-findings/summary`]: summary,
    [`GET ${P}/security-findings`]: ({ query }) => findings(query),
    [`GET ${HOST}/security-checks`]: async (c) => (liveHost(c), { checks: await available(SCAN_CHECKS) }),
    [`GET ${HOST}/security-scan`]: (c) => scanView(hostOf(c), security.asked(c, c.query.get("scan_id"))),
    [`POST ${HOST}/security-scan`]: (c) => scanView(liveHost(c), security.again(hostOf(c))),
    [`GET ${HOST}/security-scans`]: (c) => ({ scans: security.of(hostOf(c)).map((s): api.ScanSummaryResponse => ({ id: s.id, started_at_unix: s.at, elapsed_ms: s.took, severity_counts: countSeverities(s.hits) })) }),
    [`GET ${HOST}/config-auditors`]: async (c) => (liveHost(c), { auditors: await available(AUDITORS) }),
    [`GET ${HOST}/config-audit`]: (c) => auditView(hostOf(c), config.asked(c, c.query.get("audit_id"))),
    [`POST ${HOST}/config-audit`]: (c) => auditView(liveHost(c), config.again(hostOf(c))),
    [`GET ${HOST}/config-audits`]: (c) => ({ audits: config.of(hostOf(c)).map((s): api.AuditSummaryResponse => ({ id: s.id, started_at_unix: s.at, elapsed_ms: s.took, risk_counts: risks(s) })) }),
};
