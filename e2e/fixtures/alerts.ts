import type { Page } from "@playwright/test";

// A made-up set of alerts and rules, answered in the browser. What a page
// changes (acknowledging, turning a rule on or off) is kept.

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

interface FakeAlert {
    id: string;
    kind: string;
    state: string;
    severity: string;
    host_id: string;
    [more: string]: unknown;
}

const RULES = [
    ["ssh_key_added", "New SSH key", "high", true, {}, 14 * MIN],
    ["login_after_failures", "Login after failed attempts", "critical", true, { failures: 10, window_min: 60 }, 3 * HOUR],
    ["finding_new", "New security finding", "high", true, { min_severity: "high" }, 5 * HOUR],
    ["login_failures", "Many failed logins", "medium", false, { failures: 50, window_min: 10 }, undefined],
    ["host_offline", "Host offline", "medium", false, { offline_min: 15 }, 2 * DAY],
] as const;

function rules() {
    return RULES.map(([kind, name, severity, enabled, params, ago]) => ({
        id: `rule-${kind}`,
        kind,
        builtin: true,
        name,
        severity,
        enabled: enabled as boolean,
        params,
        scope: {},
        cooldown_sec: 3600,
        last_alert_at_ms: ago && Date.now() - ago,
    }));
}

function alerts(): FakeAlert[] {
    const alert = (id: string, kind: string, ago: number, over: object): FakeAlert => ({
        id,
        project_id: "p",
        rule_id: `rule-${kind}`,
        rule_name: RULES.find((r) => r[0] === kind)![1],
        kind,
        host_id: "host-web",
        hostname: "web-fra-01",
        state: "open",
        severity: "high",
        count: 1,
        opened_at_ms: Date.now() - ago,
        last_seen_at_ms: Date.now() - ago,
        ...over,
    });
    return [
        alert("a1", "ssh_key_added", 14 * MIN, {
            title: "New SSH key for deploy",
            detail: "ssh-ed25519 SHA256:Rw9sPd3KxVn6Hq1ZyTb8GmJc5FuLa0EoXi7QtNk2BvY in /home/deploy/.ssh/authorized_keys.",
        }),
        alert("a2", "login_after_failures", 3 * HOUR, {
            severity: "critical",
            title: "root logged in from 203.0.113.200 after 37 failed attempts",
            detail: "By password at 2026-12-22 05:11 UTC.",
            count: 2,
            opened_at_ms: Date.now() - 4 * HOUR,
        }),
        alert("a3", "finding_new", 5 * HOUR, { title: "Root can log in with a password", host_id: "host-ad", hostname: "ad-ams-01" }),
        alert("a4", "ssh_key_added", 2 * DAY, {
            title: "New SSH key for ada",
            state: "acknowledged",
            acknowledged_at_ms: Date.now() - 47 * HOUR,
            acknowledged_by_name: "ada",
        }),
        alert("a5", "host_offline", 2 * DAY, {
            title: "Host is offline",
            severity: "medium",
            state: "resolved",
            host_id: "host-cache",
            hostname: "cache-fra-01",
            count: 3,
            resolved_at_ms: Date.now() - 46 * HOUR,
            resolved_reason: "The host is back online.",
        }),
    ];
}

export interface AlertOptions {
    // The project never had an alert.
    none?: boolean;
    // More open alerts than fit a page.
    more?: number;
}

// fakeAlerts answers the alert routes of every project on this page.
export async function fakeAlerts(page: Page, { none = false, more = 0 }: AlertOptions = {}) {
    const all = none ? [] : alerts();
    for (let i = 0; i < more; i++) {
        all.push({ ...all[0], id: `more-${i}`, title: `New SSH key for user-${i}` });
    }
    const allRules = rules();
    const calls: string[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/(alerts|alert_rules)(\/|\?|$)/, (route) => {
        const url = new URL(route.request().url());
        const path = url.pathname.replace(/.*\/projects\/[^/]+/, "");
        if (route.request().method() !== "GET") calls.push(`${route.request().method()} ${path} ${route.request().postData()}`);
        if (path === "/alerts/summary") {
            const open = all.filter((a) => a.state === "open");
            const by_severity: Record<string, number> = {};
            for (const a of open) by_severity[a.severity] = (by_severity[a.severity] ?? 0) + 1;
            return route.fulfill({ json: { open: open.length, by_severity } });
        }
        if (path === "/alerts/acknowledge") {
            const { ids } = route.request().postDataJSON() as { ids: string[] };
            const open = all.filter((a) => ids.includes(a.id) && a.state === "open");
            for (const a of open) Object.assign(a, { state: "acknowledged", acknowledged_at_ms: Date.now(), acknowledged_by_name: "admin" });
            return route.fulfill({ json: { acknowledged: open.length } });
        }
        if (path === "/alerts") {
            const only = (name: string, of: string) => !url.searchParams.has(name) || url.searchParams.get(name)!.split(",").includes(of);
            const found = all.filter(
                (a) => only("state", a.state) && only("severity", a.severity) && only("kind", a.kind) && only("host_id", a.host_id),
            );
            const from = Number(url.searchParams.get("cursor") ?? 0);
            const next = from + 50 < found.length ? String(from + 50) : undefined;
            return route.fulfill({ json: { alerts: found.slice(from, from + 50), next_cursor: next } });
        }
        const rule = allRules.find((r) => path === `/alert_rules/${r.id}`);
        if (rule) {
            rule.enabled = (route.request().postDataJSON() as { enabled: boolean }).enabled;
            return route.fulfill({ json: rule });
        }
        return route.fulfill({ json: { rules: allRules, collection_interval_sec: 3600 } });
    });
    return { calls };
}
