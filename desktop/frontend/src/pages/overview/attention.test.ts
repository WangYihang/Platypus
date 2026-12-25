import { ApiError } from "@/lib/apiError";
import { describe, expect, it } from "vitest";

import type { AgentUpgradeHost, HostRef, Problem, ProblemsPage } from "@/lib/api";
import type { PluginUpdate } from "@/lib/api/agents/plugins";
import { toAccess } from "@/lib/permissions";
import { accessAs } from "@/testing/access";

import { allClear, attention, type Source, type Sources } from "./attention";

const refetch = () => undefined;
const ok = <T>(data: T): Source<T> => ({ data, error: null, refetch });
const failed: Source<never> = { error: new ApiError(500, "boom"), refetch };
const loading: Source<never> = { error: null, refetch };

const HOUR = 3600_000;
const ref = (hostname: string, hoursAway = 0): HostRef => ({
    id: hostname,
    hostname,
    alias: "",
    last_seen_at: new Date(Date.now() - hoursAway * HOUR).toISOString(),
});
const agent = (hostname: string, over: Partial<AgentUpgradeHost> = {}): AgentUpgradeHost => ({
    host_id: hostname,
    agent_id: hostname,
    hostname,
    online: true,
    build_version: "2.4.1",
    legacy_agent: false,
    outdated: true,
    held_back: false,
    blocks: [],
    ...over,
});
const heldBack = (hostname: string, ...plugins: string[]) =>
    agent(hostname, { held_back: true, blocks: plugins.map((plugin_id) => ({ plugin_id })) as AgentUpgradeHost["blocks"] });
const agents = (...hosts: AgentUpgradeHost[]) =>
    ok({
        latest_agent_version: "2.6.0",
        affected_hosts: hosts.length,
        online_affected_hosts: 0,
        held_back_hosts: 0,
        outdated_hosts: 0,
        held_back_plugin_count: 0,
        held_back_plugins: [],
        hosts,
    });
const plugin = (plugin_id: string, behind: number, online = behind): PluginUpdate => ({
    plugin_id,
    publisher_key_id: "k",
    publisher_status: "marketplace",
    installed: [],
    latest_version: "1.4.0",
    hosts_behind: behind,
    online_hosts_behind: online,
});

const HOSTS = {
    approved: 18,
    online: 18,
    waiting: 0,
    offline: 0,
    recently_offline: 0,
    recently_offline_days: 7,
    pending: 0,
    recently_offline_hosts: [],
    pending_hosts: [],
};
const FINDINGS = { critical: 0, high: 0, hosts: 0, categories: [], scanned_hosts: 18 };
const NO_COUNTS = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
const PROBLEMS: ProblemsPage = {
    items: [], counts: NO_COUNTS, kinds: {}, hosts: 0, expected: 0, can_mark: true, all_kinds: ["hardware"],
    coverage: [{ kind: "hardware", checked: 18, failed: 0, never: 0 }],
};
const worst = {
    host_id: "h1", hostname: "db-01", kind: "hardware", item: "name:md0", problem: "raid_degraded", severity: "high", title: "A RAID is missing a disk",
    first_seen_unix: 1, checked_at_unix: 2,
} as Problem;
const quiet: Sources = {
    access: accessAs("admin"),
    hosts: ok(HOSTS),
    findings: ok(FINDINGS),
    problems: ok(PROBLEMS),
    alerts: ok({ open: 0, by_severity: {}, failing_channels: 0 }),
    agents: agents(),
    plugins: ok([]),
};
const busy: Sources = {
    access: accessAs("admin"),
    hosts: ok({
        ...HOSTS,
        online: 13,
        offline: 5,
        recently_offline: 3,
        pending: 1,
        recently_offline_hosts: [ref("files-ams-01", 26), ref("cache-fra-01", 3), ref("ci-ams-03", 1)],
        pending_hosts: [ref("edge-sin-03")],
    }),
    problems: ok(PROBLEMS),
    findings: ok({
        critical: 2,
        high: 5,
        hosts: 4,
        categories: [{ category: "ssh", count: 3 }, { category: "sysctl", count: 2 }, { category: "cron", count: 2 }],
        scanned_hosts: 18,
    }),
    alerts: ok({ open: 3, by_severity: { medium: 1, critical: 2 }, failing_channels: 0 }),
    agents: agents(heldBack("db-fra-01", "a", "b"), heldBack("db-fra-02", "b", "c")),
    plugins: ok([plugin("com.platypus.sys-net-linux", 6)]),
};
const rows = (s: Sources) => attention("shop", s).rows.map(({ key, title, detail }) => ({ key, title, detail }));
const only = (s: Partial<Sources>) => {
    const r = rows({ ...quiet, ...s });
    expect(r).toHaveLength(1);
    return `${r[0]!.title} | ${r[0]!.detail}`;
};

describe("attention", () => {
    it("names the worst problem of the hosts and leads to those that count", () => {
        const problems = ok({ ...PROBLEMS, items: [worst], counts: { ...NO_COUNTS, high: 1, medium: 2, low: 5 } });
        expect(attention("prod", { ...quiet, problems }).rows).toEqual([
            {
                key: "problems",
                tone: "danger",
                title: "3 problems on the hosts",
                detail: "The worst: A RAID is missing a disk on db-01.",
                action: { label: "View problems", to: "/projects/prod/inventory/problems?severity=critical&severity=high&severity=medium" },
            },
        ]);
    });

    it("does not say that nothing is broken where nothing was checked", () => {
        const none = "No problem is known on the hosts that were checked.";
        expect(allClear(accessAs("admin"), HOSTS, FINDINGS, PROBLEMS)).toContain(none);
        expect(allClear(accessAs("admin"), HOSTS, FINDINGS, { ...PROBLEMS, coverage: [] })).not.toContain(none);
    });

    it("has a row with a count, a sentence and an action per problem", () => {
        const a = attention("shop", busy);
        expect(a).toMatchObject({ checking: false, failed: [] });
        expect(rows(busy)).toEqual([
            { key: "alerts", title: "3 open alerts", detail: "2 critical and 1 medium." },
            {
                key: "findings",
                title: "2 critical and 5 high security findings",
                detail: "On 4 hosts, mostly SSH and sysctl checks.",
            },
            {
                key: "pending",
                title: "1 host awaiting approval",
                detail: "edge-sin-03 can’t open links until someone approves it.",
            },
            {
                key: "offline",
                title: "3 hosts offline",
                detail: "files-ams-01, cache-fra-01 and ci-ams-03. The longest has been away for a day.",
            },
            {
                key: "agents",
                title: "2 agents are too old for 3 plugin updates",
                detail: "db-fra-01 and db-fra-02 run 2.4.1.",
            },
            { key: "plugins", title: "1 plugin has an update", detail: "1.4.0, 6 hosts behind." },
        ]);
        expect(a.rows.map((r) => ("to" in r.action ? r.action.to : r.action.upgrade.length))).toEqual([
            "/projects/shop/alerts",
            "/projects/shop/security?severity=critical,high",
            "/projects/shop/hosts/enrollment/approvals",
            "/projects/shop/hosts?status=offline&sort=last_seen&desc=true",
            "/projects/shop/hosts?agent=outdated&status=online",
            1,
        ]);
        // Red is for security, offline is grey.
        expect(a.rows.map((r) => r.tone)).toEqual(["critical", "critical", "warning", "neutral", "info", "info"]);
    });

    it.each(["viewer", "operator"])("shows a %s only what they may act on", (role) => {
        // What an admin's session left in the cache does not count either.
        expect(rows({ ...busy, access: accessAs(role) }).map((r) => r.key)).toEqual(["alerts", "findings", "offline"]);
        // Nor does it wait for what is never asked.
        expect(attention("shop", { ...quiet, access: accessAs(role), agents: loading, plugins: loading })).toEqual({
            rows: [],
            checking: false,
            failed: [],
        });
    });

    it("says which source failed and keeps the other rows", () => {
        const a = attention("shop", { ...busy, findings: failed, plugins: failed });
        expect(a.rows.map((r) => r.key)).toEqual(["alerts", "pending", "offline", "agents"]);
        expect(a.failed.map((f) => f.what)).toEqual(["security findings", "plugin updates"]);
        // Old data stays next to the failure of its refresh.
        const stale = attention("shop", { ...busy, findings: { ...busy.findings, error: new ApiError(500, "boom") } });
        expect(stale.rows).toHaveLength(6);
        expect(stale.failed).toHaveLength(1);
    });

    it("is still checking until all, the permissions included, have answered", () => {
        expect(attention("shop", { ...quiet, agents: loading }).checking).toBe(true);
        expect(attention("shop", { ...quiet, access: toAccess(undefined) }).checking).toBe(true);
        const noRole = attention("shop", { ...quiet, access: toAccess(undefined, { error: failed.error }) });
        expect(noRole).toMatchObject({ checking: false, failed: [{ what: "what you may do" }] });
    });

    it("has the rows a custom role may act on", () => {
        const access = accessAs(["hosts:manage", "plugins:read"]);
        expect(rows({ ...busy, access }).map((r) => r.key)).toEqual(["alerts", "findings", "pending", "offline"]);
        expect(attention("shop", { ...quiet, access, agents: loading, plugins: loading }).checking).toBe(false);
        expect(allClear(access, HOSTS, FINDINGS)).toContain("No approval is waiting.");
    });

    it("lets hosts rest that have been away for long", () => {
        expect(rows({ ...quiet, hosts: ok({ ...HOSTS, online: 16, offline: 2 }) })).toEqual([]);
    });

    it("counts only the agents and plugins an upgrade can reach", () => {
        expect(rows({ ...quiet, agents: agents(agent("a", { online: false })), plugins: ok([plugin("x", 2, 0)]) })).toEqual([]);
        expect(only({ plugins: ok([plugin("x", 3, 1)]) })).toBe("1 plugin has an update | 1.4.0, 3 hosts behind, 2 of them offline.");
    });

    it("names a withdrawn plugin and leads to its hosts", () => {
        const withdrawn = (id: string, hosts: number): PluginUpdate => ({
            ...plugin(id, 0),
            installed: [
                { version: "1.1.0", hosts: 5 },
                { version: "1.0.0", hosts, withdrawn_reason: "sends data away" },
            ],
            withdrawn_hosts: Array.from({ length: hosts }, (_, i) => ({ id: `h${i}` })),
        });
        const row = (...updates: PluginUpdate[]) => attention("shop", { ...quiet, plugins: ok(updates) }).rows[0];
        expect(only({ plugins: ok([withdrawn("x", 2)]) })).toBe("1 plugin was withdrawn | 1.0.0 is on 2 hosts: sends data away");
        expect(only({ plugins: ok([withdrawn("x", 1), withdrawn("y", 1)]) })).toBe("2 plugins were withdrawn | x and y.");
        expect(row(withdrawn("x", 1))?.action).toEqual({ label: "Show host", to: "/projects/shop/hosts/h0/plugins" });
        expect(row(withdrawn("x", 2))?.action).toMatchObject({ label: "Show hosts" });
    });

    it("words one, many and mixed", () => {
        expect(only({ alerts: ok({ open: 1, by_severity: { medium: 1 }, failing_channels: 0 }) })).toBe("1 open alert | 1 medium.");
        const hosts = (over: object) => ok({ ...HOSTS, ...over });
        expect(only({ hosts: hosts({ recently_offline: 1, offline: 1, recently_offline_hosts: [ref("web", 2)] }) })).toBe(
            "1 host offline | web has been away for 2 hours.",
        );
        expect(only({ hosts: hosts({ pending: 9, pending_hosts: [ref("a"), ref("b"), ref("c")] }) })).toBe(
            "9 hosts awaiting approval | a, b, c and 6 more can’t open links until someone approves them.",
        );
        const found = (critical: number, high: number, ...counts: number[]) =>
            ok({ ...FINDINGS, critical, high, hosts: 1, categories: counts.map((count, i) => ({ category: `c${i}`, count })) });
        expect(only({ findings: found(1, 0, 1) })).toBe("1 critical security finding | On 1 host, from c0 checks.");
        expect(only({ findings: found(0, 8, 2, 2, 2, 2) })).toBe("8 high security findings | On 1 host.");
        expect(only({ findings: found(0, 8, 5, 3) })).toBe("8 high security findings | On 1 host, mostly c0 checks.");
        expect(only({ agents: agents(agent("a"), heldBack("b", "x")) })).toBe(
            "2 agents have an update | a and b run 2.4.1. 1 is too old for 1 plugin update.",
        );
        expect(only({ agents: agents(agent("a"), agent("b", { build_version: "2.5.0" })) })).toBe(
            "2 agents have an update | a and b.",
        );
        expect(only({ plugins: ok(["a", "b", "c", "d", "e"].map((id) => plugin(id, 1))) })).toBe(
            "5 plugins have an update | a, b, c and 2 more.",
        );
    });
});

describe("allClear", () => {
    it("says what it rests on and what it leaves out", () => {
        expect(allClear(accessAs("admin"), HOSTS, FINDINGS)).toBe(
            "No alert is open. Every host is online. No approval, agent upgrade or plugin update is waiting. Security scans found nothing critical or high.",
        );
        expect(allClear(accessAs("viewer"), { ...HOSTS, online: 16, offline: 2 }, { ...FINDINGS, scanned_hosts: 17 })).toBe(
            "No alert is open. 2 hosts have been offline for more than 7 days; the rest are online. Security scans found nothing critical or high. 1 host has not been scanned.",
        );
        expect(allClear(accessAs("viewer"), { ...HOSTS, approved: 1, online: 0, offline: 1 }, { ...FINDINGS, scanned_hosts: 0 })).toBe(
            "No alert is open. Every host has been offline for more than 7 days. No host has been scanned for security problems yet.",
        );
    });
});
