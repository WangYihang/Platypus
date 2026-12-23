import { alertsHref, hostsHref, projectHref } from "@/layout/nav";
import type { Tone } from "@/layout/theme";
import type { AgentUpgradeSummary, AlertsSummary, FindingsSummary, HostRef, HostSummary, ProblemsPage } from "@/lib/api";
import type { PluginUpdate } from "@/lib/api/agents/plugins";
import { hostName } from "@/lib/hostName";
import { listWords } from "@/lib/listWords";
import type { Access } from "@/lib/permissions";
import { URGENT } from "@/lib/queries/problems";
import { severityTone, worstSeverity } from "@/lib/severity";
import { ago } from "@/lib/time";
import { problemTitle } from "@/pages/inventory/problemText";
import { t } from "@/i18n";
import { plural } from "@/pages/fleet/agentUpgrades";

// What the Overview's "Needs attention" says. Each row counts one thing in
// the whole project, as the server counted it.

// Source is one answer of the server: neither data nor error while it is
// on its way.
export interface Source<T> {
    data?: T;
    error: unknown;
    refetch: () => unknown;
}

export interface Sources {
    access: Access;
    hosts: Source<HostSummary>;
    findings: Source<FindingsSummary>;
    // Only for who may see them.
    problems: Source<ProblemsPage>;
    alerts: Source<AlertsSummary>;
    // Only for who may act on them.
    agents: Source<AgentUpgradeSummary>;
    plugins: Source<PluginUpdate[]>;
}

export interface AttentionRow {
    key: "alerts" | "problems" | "findings" | "pending" | "offline" | "agents" | "plugins";
    tone: Tone;
    title: string;
    // A machine value the detail starts with.
    code?: string;
    detail: string;
    action: { label: string; to: string } | { label: string; upgrade: PluginUpdate[] };
}

export interface Attention {
    rows: AttentionRow[];
    // Something has not answered yet.
    checking: boolean;
    // What could not be loaded, so nothing is known about it.
    failed: { what: string; error: unknown; refetch: () => unknown }[];
}

export function attention(slug: string, sources: Sources): Attention {
    const { access, hosts, findings, problems, alerts, agents, plugins } = sources;
    const mayUpgrade = access.can("hosts:upgrade");
    const mayUpdate = mayUpdatePlugins(access);
    const rows: (AttentionRow | null)[] = [
        alerts.data ? alertsRow(slug, alerts.data) : null,
        problems.data ? problemsRow(slug, problems.data) : null,
        findings.data ? findingsRow(slug, findings.data) : null,
        access.can("hosts:manage") && hosts.data ? pendingRow(slug, hosts.data) : null,
        hosts.data ? offlineRow(slug, hosts.data) : null,
        mayUpgrade && agents.data ? agentsRow(slug, agents.data) : null,
        mayUpdate && plugins.data ? pluginsRow(plugins.data) : null,
    ];

    const read: { what: string; error: unknown; done: boolean; refetch: () => unknown }[] = [
        { what: "what you may do", error: access.error, done: access.known, refetch: access.refetch },
        { what: "the hosts", ...settled(hosts) },
        { what: "security findings", ...settled(findings) },
        { what: "the alerts", ...settled(alerts) },
    ];
    if (access.can("inventory:read")) read.push({ what: t("problems:overview.what"), ...settled(problems) });
    if (mayUpgrade) read.push({ what: "agent upgrades", ...settled(agents) });
    if (mayUpdate) read.push({ what: "plugin updates", ...settled(plugins) });
    return {
        rows: rows.filter((r) => r !== null),
        checking: read.some((r) => !r.done && !r.error),
        failed: read.filter((r) => r.error).map(({ what, error, refetch }) => ({ what, error, refetch })),
    };
}

// mayUpdatePlugins is for who may both list the updates and install them.
export const mayUpdatePlugins = ({ can }: Access) => can("plugins:read") && can("plugins:manage");

function settled(s: Source<unknown>) {
    return { error: s.error, done: s.data !== undefined, refetch: s.refetch };
}

// noProblem says so only where hosts were looked at.
const noProblem = (p?: ProblemsPage) => p?.coverage.some((c) => c.checked > 0) && t("problems:overview.none");

// allClear is what "Nothing needs attention" rests on, and what it does
// not cover: hosts nobody has seen for long or never scanned.
export function allClear(access: Access, hosts: HostSummary, findings: FindingsSummary, problems?: ProblemsPage): string {
    const gone = hosts.offline - hosts.recently_offline;
    const unscanned = hosts.approved - findings.scanned_hosts;
    const away = `been offline for more than ${hosts.recently_offline_days} days`;
    const waiting = [
        access.can("hosts:manage") && "approval",
        access.can("hosts:upgrade") && "agent upgrade",
        mayUpdatePlugins(access) && "plugin update",
    ].filter((w) => w !== false);
    return [
        "No alert is open.",
        noProblem(problems),
        gone === 0 && "Every host is online.",
        gone > 0 && gone < hosts.approved && `${plural(gone, "host has", "hosts have")} ${away}; the rest are online.`,
        gone > 0 && gone === hosts.approved && `Every host has ${away}.`,
        waiting.length > 0 && `No ${listWords(waiting, "or")} is waiting.`,
        findings.scanned_hosts > 0 && "Security scans found nothing critical or high.",
        unscanned > 0 && findings.scanned_hosts > 0 && `${plural(unscanned, "host has", "hosts have")} not been scanned.`,
        findings.scanned_hosts === 0 && "No host has been scanned for security problems yet.",
    ]
        .filter(Boolean)
        .join(" ");
}

const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const;

// alertsRow is what changed; the rows after it are how things are.
function alertsRow(slug: string, a: AlertsSummary): AttentionRow | null {
    if (a.open === 0) return null;
    const counts = SEVERITIES.flatMap((s) => (a.by_severity[s] ? `${a.by_severity[s]} ${s}` : []));
    return {
        key: "alerts",
        tone: severityTone(worstSeverity(a.by_severity) ?? "info"),
        title: plural(a.open, "open alert"),
        detail: `${listWords(counts)}.`,
        action: { label: a.open === 1 ? "View alert" : "View alerts", to: alertsHref(slug) },
    };
}

// problemsRow is what is broken: the worst by name, the others counted.
function problemsRow(slug: string, { counts, items }: ProblemsPage): AttentionRow | null {
    const count = URGENT.reduce((n, s) => n + counts[s], 0);
    const [worst] = items;
    if (count === 0 || !worst) return null;
    const host = hostName({ id: worst.host_id, hostname: worst.hostname });
    return {
        key: "problems",
        tone: severityTone(worst.severity),
        title: t("problems:overview.title", { count }),
        detail: t("problems:overview.worst", { title: problemTitle(worst), host }),
        action: {
            label: t("problems:overview.view", { count }),
            to: projectHref(slug, `inventory/problems?${URGENT.map((s) => `severity=${s}`).join("&")}`),
        },
    };
}

function findingsRow(slug: string, f: FindingsSummary): AttentionRow | null {
    const total = f.critical + f.high;
    if (total === 0) return null;
    const counts = [f.critical && `${f.critical} critical`, f.high && `${f.high} high`].filter(Boolean).join(" and ");
    return {
        key: "findings",
        tone: "critical",
        title: `${counts} security ${total === 1 ? "finding" : "findings"}`,
        detail: `On ${plural(f.hosts, "host")}${mostly(f.categories, total)}.`,
        action: { label: "Open findings", to: projectHref(slug, "security?severity=critical,high") },
    };
}

// mostly names the one or two categories that make up more than half.
function mostly(categories: FindingsSummary["categories"], total: number): string {
    const top = categories.slice(0, (categories[0]?.count ?? 0) * 2 > total ? 1 : 2);
    const sum = top.reduce((n, c) => n + c.count, 0);
    if (sum * 2 <= total) return "";
    const names = top.map((c) => (c.category === "ssh" ? "SSH" : c.category));
    return `, ${sum === total ? "from" : "mostly"} ${listWords(names)} checks`;
}

function pendingRow(slug: string, h: HostSummary): AttentionRow | null {
    if (h.pending === 0) return null;
    return {
        key: "pending",
        tone: "warning",
        title: `${plural(h.pending, "host")} awaiting approval`,
        detail: `${names(h.pending_hosts, h.pending)} can’t open links until someone approves ${h.pending === 1 ? "it" : "them"}.`,
        action: {
            label: h.pending === 1 ? "Review host" : "Review hosts",
            to: projectHref(slug, "hosts/enrollment/approvals"),
        },
    };
}

// offlineRow leaves out hosts that have been away for longer than the
// server's window: they are gone rather than news, and Fleet counts them.
function offlineRow(slug: string, h: HostSummary): AttentionRow | null {
    const n = h.recently_offline;
    if (n === 0) return null;
    const longest = h.recently_offline_hosts[0];
    const who = names(h.recently_offline_hosts, n);
    const away = longest ? ago(longest.last_seen_at) : "";
    return {
        key: "offline",
        tone: "neutral",
        title: `${plural(n, "host")} offline`,
        detail: n === 1 ? `${who} has been away for ${away}.` : `${who}. The longest has been away for ${away}.`,
        // The list has the long gone too, after these.
        action: {
            label: n === 1 ? "View host" : "View hosts",
            to: hostsHref(slug, { status: "offline", sort: "last_seen", desc: "true" }),
        },
    };
}

// agentsRow counts online agents only: an upgrade cannot reach the others.
function agentsRow(slug: string, s: AgentUpgradeSummary): AttentionRow | null {
    const hosts = s.hosts.filter((h) => h.online);
    if (hosts.length === 0) return null;
    const heldBack = hosts.filter((h) => h.held_back);
    const blocked = new Set(heldBack.flatMap((h) => h.blocks.map((b) => b.plugin_id))).size;
    const tooOld = `too old for ${plural(blocked, "plugin update")}`;
    const all = heldBack.length === hosts.length;
    const versions = new Set(hosts.map((h) => h.build_version));
    const who = listWords(shorten(hosts.map((h) => h.hostname || h.host_id.slice(0, 8)), hosts.length));
    const runs =
        versions.size === 1 && hosts[0]?.build_version
            ? `${who} ${hosts.length === 1 ? "runs" : "run"} ${hosts[0].build_version}.`
            : `${who}.`;
    return {
        key: "agents",
        tone: "info",
        title: all
            ? `${plural(hosts.length, "agent is", "agents are")} ${tooOld}`
            : `${plural(hosts.length, "agent has", "agents have")} an update`,
        detail: !all && heldBack.length > 0 ? `${runs} ${plural(heldBack.length, "is", "are")} ${tooOld}.` : runs,
        action: { label: hosts.length === 1 ? "Show host" : "Show hosts", to: hostsHref(slug, { agent: "outdated", status: "online" }) },
    };
}

// pluginsRow lists the plugins that at least one online host runs an older
// version of.
function pluginsRow(updates: PluginUpdate[]): AttentionRow | null {
    const behind = updates.filter((u) => u.latest_version && u.online_hosts_behind > 0);
    const [first] = behind;
    if (!first) return null;
    const hosts = (u: PluginUpdate) => `${plural(u.hosts_behind, "host")} behind`;
    const away = first.hosts_behind - first.online_hosts_behind;
    return {
        key: "plugins",
        tone: "info",
        title: plural(behind.length, "plugin has an update", "plugins have an update"),
        ...(behind.length === 1
            ? { code: first.plugin_id, detail: `${first.latest_version}, ${hosts(first)}${away > 0 ? `, ${away} of them offline` : ""}.` }
            : { detail: `${listWords(shorten(behind.map((u) => u.plugin_id), behind.length))}.` }),
        action: { label: "Review upgrades…", upgrade: behind },
    };
}

const NAMES = 3;

function shorten(all: string[], total: number): string[] {
    const shown = all.slice(0, NAMES);
    return total > shown.length ? [...shown, `${total - shown.length} more`] : shown;
}

function names(hosts: HostRef[], total: number): string {
    return listWords(shorten(hosts.map((h) => hostName({ id: h.id, hostname: h.hostname, primary_alias: h.alias })), total));
}
