import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { DAY, HOUR, OPENED, now } from "../world/time";
import { fleet, hostsIn } from "../world/world";
import { USER } from "./about";
import { collectedAt } from "./audits";
import { backupProblems } from "./backups";
import { failedServices } from "./collected";
import { bySeverity, countSeverities, textsOf } from "./findings";
import { hardwareProblems } from "./hardware";
import { hasTag } from "./host_tags";
import { has, lets, page } from "./pages";
import { type Call, P, type Routes } from "./server";

type Raw = Pick<api.Problem, "kind" | "problem" | "severity" | "item" | "name" | "detail" | "first_seen_unix">;

const problemsOf = (h: Host): Raw[] => !h.linux ? [] : [
    ...failedServices(h).map((s): Raw => ({ kind: "services", problem: "service_failed", severity: "high", item: s.name, name: s.name, detail: `exit code ${s.exitCode}`, first_seen_unix: s.since })),
    ...hardwareProblems(h).map((p): Raw => ({ kind: "hardware", problem: p.problem, severity: p.severity, item: p.item, name: p.item, detail: p.evidence, first_seen_unix: p.since })),
    ...backupProblems(h).map(({ check, result, since }): Raw => ({ kind: "backups", problem: result.problem!, severity: result.problem === "backup_small" ? "medium" : "high", item: check.id, name: check.name, detail: result.detail, first_seen_unix: since })),
];

/** What somebody knows of and does not want to see any more. */
const expected = new Map<string, api.ProblemExpected>();
const keyOf = (p: { host_id?: string; kind: string; item: string; problem: string }) => [p.host_id, p.kind, p.item, p.problem].join(" ");
/** What somebody said of a problem of this host, or of all. */
export function expectedOn(project: string, p: Parameters<typeof keyOf>[0]): api.ProblemExpected | undefined {
    const all = expected.get(keyOf({ ...p, host_id: project }));
    return expected.get(keyOf(p)) ?? (all && { ...all, everywhere: true });
}
for (const h of fleet) {
    const note = h.facts.mds?.accepted;
    if (note) expected.set(keyOf({ host_id: h.id, kind: "hardware", item: "mds", problem: "cpu_vulnerable" }), { marked_by: USER.username, marked_at_unix: OPENED - 25 * DAY - 11 * HOUR - 2411, note });
}

async function list({ at, query }: Call): Promise<api.Problems> {
    const hosts = hostsIn(at.project);
    const all = await Promise.all(hosts.flatMap((h) => problemsOf(h).map(async (p): Promise<api.Problem> => {
        const { title, description, remediation } = await textsOf(`${p.kind}.${p.problem}`);
        const whole = { ...p, host_id: h.id, hostname: h.facts.name, title, description, remediation, checked_at_unix: collectedAt(h) };
        return { ...whole, expected: expectedOn(h.project.id, whole) };
    })));
    const tag = query.get("tag");
    const tagged = new Set(hosts.filter((h) => !tag || hasTag(h, tag)).map((h) => h.id));
    const asked = query.getAll("problem");
    const text = (p: api.Problem) => has(query, p.hostname, p.item, p.name, p.title, p.detail) || asked.includes(`${p.kind}.${p.problem}`);
    const found = all.filter((p) => tagged.has(p.host_id!) && lets(query, "host_id", p.host_id) && text(p));
    const known = query.get("expected") === "true";
    const open = found.filter((p) => !!p.expected === known);
    const shown = open.filter((p) => lets(query, "kind", p.kind) && lets(query, "severity", p.severity));
    const down = query.get("desc") === "false" ? -1 : 1;
    const by: Record<string, (a: api.Problem, b: api.Problem) => number> = { first_seen: (a, b) => down * (b.first_seen_unix - a.first_seen_unix), host: (a, b) => -down * a.hostname.localeCompare(b.hostname) };
    const { items, next_cursor } = page(shown.sort(by[query.get("sort") ?? ""] ?? ((a, b) => -down * bySeverity(a, b))), query);
    const kinds: api.ProblemCoverage["kind"][] = ["hardware", "services", "backups"];
    return {
        problems: items, next_cursor, hosts: new Set(shown.map((p) => p.host_id)).size, counts: countSeverities(shown), kinds: Object.fromEntries(kinds.map((k) => [k, open.filter((p) => p.kind === k).length])), all_kinds: kinds,
        coverage: kinds.map((kind) => ({ kind, checked: hosts.filter((h) => h.linux).length, failed: 0, never: 0 })), can_mark: true, expected: found.filter((p) => p.expected).length,
    };
}

export const problemRoutes: Routes = {
    [`GET ${P}/problems`]: list,
    [`PUT ${P}/problems/expected`]: async (c) => {
        const { note, ...key } = await c.json<Parameters<typeof keyOf>[0] & { note?: string }>();
        expected.set(keyOf({ host_id: c.at.project, ...key }), { marked_by: USER.username, marked_at_unix: now(), note });
        return {};
    },
    [`DELETE ${P}/problems/expected`]: ({ at, query }) => {
        const [host_id = at.project, kind = "", item = "", problem = ""] = ["host_id", "kind", "item", "problem"].map((name) => query.get(name) ?? undefined);
        expected.delete(keyOf({ host_id, kind, item, problem }));
        return {};
    },
};
