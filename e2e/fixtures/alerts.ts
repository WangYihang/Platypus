import type { Page, Route } from "@playwright/test";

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
    ["usage_high", "High usage", "medium", false, { metric: "disk", limit_percent: 90, high_min: 15 }, undefined],
    ["host_health", "Host health", "high", true, { min_severity: "high" }, undefined],
    ["service_failed", "Failed service", "high", true, { min_severity: "medium" }, undefined],
    ["backup_problem", "Backup problem", "high", true, { min_severity: "medium" }, undefined],
    ["vulnerability_new", "New vulnerability", "high", true, { min_severity: "high" }, undefined],
    ["oom_kill", "Out of memory", "medium", true, {}, 40 * MIN],
    ["item_new", "New on a host", "medium", false, { items: ["entry", "container", "port"] }, undefined],
    ["file_changed", "Watched file changed", "high", true, { min_severity: "high" }, undefined],
    ["machine_changed", "Different machine", "medium", false, {}, undefined],
] as const;

function rules() {
    return RULES.map(([kind, name, severity, enabled, params, ago]) => ({
        id: `rule-${kind}`,
        kind,
        builtin: true,
        name,
        default_name: true,
        severity,
        enabled: enabled as boolean,
        params,
        scope: {} as object,
        cooldown_sec: 3600,
        channels: kind === "ssh_key_added" ? [{ id: "w1", name: "On-call channel" }] : ([] as object[]),
        last_alert_at_ms: ago && Date.now() - ago,
    }));
}

function alerts(): FakeAlert[] {
    const alert = (id: string, kind: string, ago: number, over: object): FakeAlert => ({
        id,
        project_id: "p",
        rule_id: `rule-${kind}`,
        rule_name: RULES.find((r) => r[0] === kind)![1],
        default_name: true,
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
            texts: {
                title: [{ code: "ssh_key_new", values: { user: "deploy" } }],
                detail: [{ code: "ssh_key_accepted", values: { fingerprint: "SHA256:Rw9sPd3KxVn6Hq1ZyTb8GmJc5FuLa0EoXi7QtNk2BvY", type: "ssh-ed25519" } }],
            },
        }),
        alert("a2", "login_after_failures", 3 * HOUR, {
            severity: "critical",
            title: "root logged in from 203.0.113.200 after 37 failed attempts",
            detail: "By password at 2026-12-22 05:11 UTC.",
            texts: {
                title: [{ code: "login_after_failures", values: { user: "root", address: "203.0.113.200", count: "37" } }],
                detail: [{ code: "login_at", values: { time: "2026-12-22 05:11" } }],
            },
            count: 2,
            opened_at_ms: Date.now() - 4 * HOUR,
        }),
        alert("a3", "finding_new", 5 * HOUR, { title: "Root can log in with a password", texts: { title: [{ code: "finding", values: { id: "ssh.permit_root_login" } }] }, host_id: "host-ad", hostname: "ad-ams-01" }),
        alert("a4", "ssh_key_added", 2 * DAY, {
            title: "New SSH key for ada",
            texts: { title: [{ code: "ssh_key_new", values: { user: "ada" } }] },
            state: "acknowledged",
            acknowledged_at_ms: Date.now() - 47 * HOUR,
            acknowledged_by_name: "ada",
        }),
        alert("a5", "host_offline", 2 * DAY, {
            title: "Host is offline",
            texts: { title: [{ code: "offline" }], resolved_reason: [{ code: "back_online" }] },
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

interface FakeMute {
    id: string;
    starts_at_ms: number;
    ends_at_ms: number;
    host_id?: string;
    rule_id?: string;
    [more: string]: unknown;
}

function mutes([memory, power, index]: readonly [string, string, string]): FakeMute[] {
    const mute = (id: string, from: number, to: number, over: object): FakeMute => ({
        id,
        starts_at_ms: Date.now() + from,
        ends_at_ms: Date.now() + to,
        created_at_ms: Date.now() + from,
        created_by: "u1",
        created_by_name: "ada",
        ...over,
    });
    const rule = (kind: string) => ({ rule_id: `rule-${kind}`, rule_kind: kind, rule_name: RULES.find((r) => r[0] === kind)![1], default_name: true });
    return [
        mute("mute-host", -40 * MIN, 80 * MIN, { host_id: "host-web", hostname: "web-fra-01", reason: memory }),
        mute("mute-tag", -2 * HOUR, 50 * MIN, { tag: "env=staging", ...rule("host_offline"), created_by_name: "omar" }),
        mute("mute-power", 3 * DAY, 3 * DAY + 2 * HOUR, { reason: power }),
        mute("mute-over", -2 * DAY, -2 * DAY + 35 * MIN, { host_id: "host-cache", hostname: "cache-fra-01", ...rule("usage_high"), reason: index, ended_by: "u1", ended_by_name: "ada" }),
    ];
}

function channels() {
    const channel = (id: string, name: string, kind: string, target: string, over: object) => ({ id, name, kind, target, enabled: true, host_events: false, events: [] as string[], language: "en-US", settings: ["url"], ...over });
    return [
        channel("w1", "On-call channel", "slack", "hooks.slack.example", { host_events: true, last_ok_at_ms: Date.now() - 14 * MIN }),
        channel("w2", "Ticket system", "json", "tickets.example.com:8443", {
            settings: ["signing_key", "url"],
            events: ["bulk_task.ended", "host.pending"],
            last_ok_at_ms: Date.now() - DAY,
            last_error: "the receiver answered HTTP 503",
            last_error_at_ms: Date.now() - 3 * MIN,
        }),
        channel("w3", "Old bot", "feishu", "open.feishu.example", { enabled: false }),
    ];
}

const deliveries = () => [
    { id: "d1", channel_id: "w1", channel_name: "On-call channel", event: "opened", state: "sent", attempts: 1, finished_at_ms: Date.now() - 14 * MIN },
    {
        id: "d2",
        channel_id: "w2",
        channel_name: "Ticket system",
        event: "opened",
        state: "failed",
        attempts: 8,
        error: "the receiver answered HTTP 503",
        finished_at_ms: Date.now() - 3 * MIN,
    },
];

const messages = () => {
    const at = (min: number) => ({ created_at_ms: Date.now() - min * MIN, finished_at_ms: Date.now() - min * MIN });
    const none = { opened: 0, resolved: 0, hosts_online: 0, hosts_offline: 0, events: 0, attempts: 1 };
    return [
        { ...none, id: "m1", state: "sent", hosts_online: 2, ...at(4) },
        { ...none, id: "m2", state: "failed", hosts_offline: 2, attempts: 8, error: "the receiver answered HTTP 503", ...at(9) },
        { ...none, id: "m3", state: "sent", opened: 1, ...at(14) },
        { ...none, id: "m4", state: "sent", opened: 3, resolved: 1, hosts_offline: 1, ...at(190) },
    ];
};

const preview = () => ({
    found: 23,
    hosts: 21,
    hosts_in_scope: 184,
    hosts_checked: 121,
    truncated: true,
    from_ms: Date.now() - 7 * DAY,
    examples: Array.from({ length: 20 }, (_, i) => ({
        host_id: `h${i}`,
        hostname: `web-fra-${String(i + 1).padStart(2, "0")}`,
        title: `deploy logged in from 203.0.113.${i + 10} after ${i + 5} failed logins`,
        detail: "The login was at 2026-12-21 05:11 UTC by the host's clock.",
    })),
});

export interface AlertOptions {
    // The project never had an alert.
    none?: boolean;
    // More open alerts than fit a page.
    more?: number;
    // What is muted: the reasons of the mute of one host, of a planned one and of one that is over.
    mutes?: readonly [string, string, string];
}

// fakeAlerts answers the alert routes of every project on this page.
export async function fakeAlerts(page: Page, { none = false, more = 0, mutes: reasons }: AlertOptions = {}) {
    const all = none ? [] : alerts();
    for (let i = 0; i < more; i++) {
        all.push({ ...all[0], id: `more-${i}`, title: `New SSH key for user-${i}` });
    }
    const allMutes = reasons ? mutes(reasons) : [];
    for (const a of all) {
        const mute = allMutes.find((m) => m.host_id === a.host_id && !m.rule_id && m.ends_at_ms > Date.now());
        if (mute && a.state !== "resolved" && a.kind !== "login_after_failures") a.muted_until_ms = mute.ends_at_ms;
    }
    const allRules = rules();
    const allChannels = none ? [] : channels();
    const sent = deliveries();
    const calls: string[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/(alerts|alert_rules|alert_channels|alert_deliveries|alert_mutes)(\/|\?|$)/, (route) => {
        const url = new URL(route.request().url());
        const path = url.pathname.replace(/.*\/projects\/[^/]+/, "");
        if (route.request().method() !== "GET") calls.push(`${route.request().method()} ${path} ${route.request().postData()}`);
        if (path === "/alerts/summary") {
            const open = all.filter((a) => a.state === "open");
            const by_severity: Record<string, number> = {};
            for (const a of open) by_severity[a.severity] = (by_severity[a.severity] ?? 0) + 1;
            return route.fulfill({ json: { open: open.length, by_severity, failing_channels: allChannels.filter((w) => w.enabled && "last_error" in w && w.last_error).length } });
        }
        if (path === "/alerts/acknowledge") {
            const { ids } = route.request().postDataJSON() as { ids: string[] };
            const open = all.filter((a) => ids.includes(a.id) && a.state === "open");
            for (const a of open) Object.assign(a, { state: "acknowledged", acknowledged_at_ms: Date.now(), acknowledged_by_name: "admin" });
            return route.fulfill({ json: { acknowledged: open.length } });
        }
        if (path === "/alerts/take" || path === "/alerts/release") {
            const { ids, take_over } = route.request().postDataJSON() as { ids: string[]; take_over?: boolean };
            const take = path.endsWith("take");
            const mine = all.filter((a) => ids.includes(a.id) && a.state === "open" && (!take || take_over || !a.taken_by));
            for (const a of mine) Object.assign(a, take ? { taken_by: "admin", taken_by_name: "admin", taken_at_ms: Date.now() } : { taken_by: undefined });
            return route.fulfill({ json: take ? { taken: mine.length, others: [] } : { released: mine.length } });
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
        if (path.startsWith("/alerts/")) {
            const alert = all.find((a) => path === `/alerts/${a.id}`);
            return route.fulfill({ json: { ...alert, deliveries: alert?.id === "a1" ? sent : undefined } });
        }
        if (path === "/alert_deliveries/m2/retry") return route.fulfill({ json: { pending: true } });
        if (path === "/alert_deliveries/d2/retry") {
            Object.assign(sent[1], { state: "pending", attempts: 0, error: undefined, next_attempt_at_ms: Date.now() });
            return route.fulfill({ json: { pending: true } });
        }
        if (path.startsWith("/alert_mutes")) {
            const host = url.searchParams.get("host_id");
            return route.fulfill({ json: { mutes: allMutes.filter((m) => !host || m.host_id === host) } });
        }
        if (path.startsWith("/alert_channels")) return channelRoute(route, path, allChannels);
        if (path === "/alert_rules/preview") return route.fulfill({ json: preview() });
        const rule = allRules.find((r) => path === `/alert_rules/${r.id}`);
        if (rule && route.request().method() === "DELETE") {
            allRules.splice(allRules.indexOf(rule), 1);
            return route.fulfill({ json: { deleted: true } });
        }
        if (rule) {
            const { channel_ids, ...change } = route.request().postDataJSON() as { channel_ids?: string[] };
            Object.assign(rule, change);
            if (channel_ids) rule.channels = allChannels.filter((w) => channel_ids.includes(w.id));
            return route.fulfill({ json: rule });
        }
        if (route.request().method() === "POST") {
            const added = { ...allRules[0], ...(route.request().postDataJSON() as object), id: "rule-own", builtin: false, last_alert_at_ms: undefined };
            allRules.push(added);
            return route.fulfill({ status: 201, json: added });
        }
        return route.fulfill({ json: { rules: allRules, collection_interval_sec: 3600 } });
    });
    return { calls };
}

function channelRoute(route: Route, path: string, all: ReturnType<typeof channels>) {
    const method = route.request().method();
    const channel = all.find((w) => path.startsWith(`/alert_channels/${w.id}`));
    if (path.endsWith("/test")) {
        const error = channel?.id === "w2" ? "the receiver answered HTTP 503" : undefined;
        return route.fulfill({ json: { ok: !error, error } });
    }
    if (path.includes("/deliveries")) return route.fulfill({ json: { deliveries: channel?.id === "w1" ? messages() : [] } });
    if (channel && method === "DELETE") {
        all.splice(all.indexOf(channel), 1);
        return route.fulfill({ json: { deleted: true } });
    }
    if (method === "GET") return route.fulfill({ json: { channels: all, server_bot: false, unavailable: { email: "this server has no mail server set; its operator sets one with --smtp-address" } } });
    const { settings, ...fields } = route.request().postDataJSON() as { settings?: { url?: string } };
    const url = settings?.url;
    if (url?.startsWith("https://10.")) {
        return route.fulfill({
            status: 400,
            json: { error: "the address is internal or reserved. The server's operator can allow it with --allow-internal-address 10.0.5.20" },
        });
    }
    const target = channel ?? { ...all[2], id: "w-new", enabled: true };
    Object.assign(target, fields, url && { target: new URL(url).host });
    if (!channel) all.push(target);
    return route.fulfill({ status: channel ? 200 : 201, json: target });
}
