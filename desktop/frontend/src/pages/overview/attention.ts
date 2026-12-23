import { alertsHref, hostHref, hostsHref, projectHref } from "@/layout/nav";
import type { Tone } from "@/layout/theme";
import type { AgentUpgradeSummary, AlertsSummary, FindingsSummary, HostRef, HostSummary, ProblemsPage } from "@/lib/api";
import type { PluginUpdate } from "@/lib/api/agents/plugins";
import { hostName } from "@/lib/hostName";
import { listWords } from "@/lib/listWords";
import type { Access } from "@/lib/permissions";
import { URGENT } from "@/lib/queries/problems";
import { severityTone, worstSeverity } from "@/lib/severity";
import { ago } from "@/lib/time";
import { problemText } from "@/pages/inventory/problemText";
import { t, word } from "@/i18n";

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
    key: "alerts" | "problems" | "findings" | "pending" | "offline" | "agents" | "withdrawn" | "plugins";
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
        mayUpdate && plugins.data ? withdrawnRow(slug, plugins.data) : null,
        hosts.data ? offlineRow(slug, hosts.data) : null,
        mayUpgrade && agents.data ? agentsRow(slug, agents.data) : null,
        mayUpdate && plugins.data ? pluginsRow(plugins.data) : null,
    ];

    const read: { what: string; error: unknown; done: boolean; refetch: () => unknown }[] = [
        { what: t("overview:attention.what.access"), error: access.error, done: access.known, refetch: access.refetch },
        { what: t("overview:attention.what.hosts"), ...settled(hosts) },
        { what: t("overview:attention.what.findings"), ...settled(findings) },
        { what: t("overview:attention.what.alerts"), ...settled(alerts) },
    ];
    if (access.can("inventory:read")) read.push({ what: t("problems:overview.what"), ...settled(problems) });
    if (mayUpgrade) read.push({ what: t("overview:attention.what.agents"), ...settled(agents) });
    if (mayUpdate) read.push({ what: t("overview:attention.what.plugins"), ...settled(plugins) });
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
    const days = hosts.recently_offline_days;
    const waiting = [
        access.can("hosts:manage") && t("overview:clear.approval"),
        access.can("hosts:upgrade") && t("overview:clear.agentUpgrade"),
        mayUpdatePlugins(access) && t("overview:clear.pluginUpdate"),
    ].filter((w) => w !== false);
    return [
        t("overview:clear.noAlert"),
        noProblem(problems),
        gone === 0 && t("overview:clear.allOnline"),
        gone > 0 && gone < hosts.approved && t("overview:clear.someAway", { count: gone, days }),
        gone > 0 && gone === hosts.approved && t("overview:clear.allAway", { count: days }),
        waiting.length > 0 && t("overview:clear.noneWaiting", { what: listWords(waiting, "or") }),
        findings.scanned_hosts > 0 && t("overview:clear.noFinding"),
        unscanned > 0 && findings.scanned_hosts > 0 && t("overview:clear.unscanned", { count: unscanned }),
        findings.scanned_hosts === 0 && t("overview:clear.neverScanned"),
    ]
        .filter(Boolean)
        .join(t("common:space"));
}

const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const;

// alertsRow is what changed; the rows after it are how things are.
function alertsRow(slug: string, a: AlertsSummary): AttentionRow | null {
    if (a.open === 0) return null;
    const counts = SEVERITIES.flatMap((s) => (a.by_severity[s] ? t(`common:bySeverity.${s}`, { n: a.by_severity[s] }) : []));
    return {
        key: "alerts",
        tone: severityTone(worstSeverity(a.by_severity) ?? "info"),
        title: t("layout:openAlerts", { count: a.open }),
        detail: t("overview:attention.sentence", { what: listWords(counts) }),
        action: { label: t("overview:attention.viewAlerts", { count: a.open }), to: alertsHref(slug) },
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
        detail: t("problems:overview.worst", { title: problemText(worst).title, host }),
        action: {
            label: t("problems:overview.view", { count }),
            to: projectHref(slug, `inventory/problems?${URGENT.map((s) => `severity=${s}`).join("&")}`),
        },
    };
}

function findingsRow(slug: string, f: FindingsSummary): AttentionRow | null {
    const total = f.critical + f.high;
    if (total === 0) return null;
    const counts = (["critical", "high"] as const).flatMap((s) => (f[s] ? t(`common:bySeverity.${s}`, { n: f[s] }) : []));
    return {
        key: "findings",
        tone: "critical",
        title: t("overview:attention.findings", { count: total, counts: listWords(counts) }),
        detail: findingsWhere(f, total),
        action: { label: t("overview:attention.openFindings"), to: projectHref(slug, "security?severity=critical,high") },
    };
}

// findingsWhere names the one or two categories that make up more than half.
function findingsWhere({ hosts, categories }: FindingsSummary, total: number): string {
    const top = categories.slice(0, (categories[0]?.count ?? 0) * 2 > total ? 1 : 2);
    const sum = top.reduce((n, c) => n + c.count, 0);
    if (sum * 2 <= total) return t("overview:attention.onHosts", { count: hosts });
    const checks = listWords(top.map((c) => word("overview:category", c.category)));
    return sum === total
        ? t("overview:attention.onHostsFrom", { count: hosts, checks })
        : t("overview:attention.onHostsMostly", { count: hosts, checks });
}

function pendingRow(slug: string, h: HostSummary): AttentionRow | null {
    if (h.pending === 0) return null;
    return {
        key: "pending",
        tone: "warning",
        title: t("overview:attention.pending", { count: h.pending }),
        detail: t("overview:attention.pendingWhy", { count: h.pending, hosts: names(h.pending_hosts, h.pending) }),
        action: {
            label: t("overview:attention.review", { count: h.pending }),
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
        title: t("overview:attention.offline", { count: n }),
        detail: t("overview:attention.offlineFor", { count: n, hosts: who, time: away }),
        // The list has the long gone too, after these.
        action: {
            label: t("overview:attention.viewHosts", { count: n }),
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
    const updates = t("overview:attention.pluginUpdates", { count: blocked });
    const all = heldBack.length === hosts.length;
    const versions = new Set(hosts.map((h) => h.build_version));
    const who = listWords(shorten(hosts.map((h) => h.hostname || h.host_id.slice(0, 8)), hosts.length));
    const runs =
        versions.size === 1 && hosts[0]?.build_version
            ? t("overview:attention.agentsRun", { count: hosts.length, hosts: who, version: hosts[0].build_version })
            : t("overview:attention.sentence", { what: who });
    return {
        key: "agents",
        tone: "info",
        title: all
            ? t("overview:attention.agentsTooOld", { count: hosts.length, updates })
            : t("overview:attention.agentUpdates", { count: hosts.length }),
        detail:
            !all && heldBack.length > 0
                ? runs + t("common:space") + t("overview:attention.someTooOld", { count: heldBack.length, updates })
                : runs,
        action: { label: t("overview:attention.showHosts", { count: hosts.length }), to: hostsHref(slug, { agent: "outdated", status: "online" }) },
    };
}

// withdrawnRow is about versions that the plugin index does not want
// anybody to run. With several hosts, the host list names them.
function withdrawnRow(slug: string, updates: PluginUpdate[]): AttentionRow | null {
    const withdrawn = updates.filter((u) => u.withdrawn_hosts?.length);
    const [first] = withdrawn;
    if (!first) return null;
    const bad = first.installed.filter((v) => v.withdrawn_reason);
    const hosts = bad.reduce((n, v) => n + v.hosts, 0);
    const [host] = first.withdrawn_hosts!;
    const one = withdrawn.length === 1;
    return {
        key: "withdrawn",
        tone: "critical",
        title: t("overview:attention.withdrawn", { count: withdrawn.length }),
        ...(one
            ? {
                  code: first.plugin_id,
                  detail: t("overview:attention.withdrawnWhy", { count: hosts, version: bad.map((v) => v.version).join(t("common:comma")), reason: bad[0]!.withdrawn_reason! }),
              }
            : { detail: t("overview:attention.sentence", { what: listWords(shorten(withdrawn.map((u) => u.plugin_id), withdrawn.length)) }) }),
        action: {
            label: t("overview:attention.showHosts", { count: one ? hosts : 2 }),
            to: one && hosts === 1 ? hostHref(slug, host!.id, "plugins") : hostsHref(slug, {}),
        },
    };
}

// pluginsRow lists the plugins that at least one online host runs an older
// version of.
function pluginsRow(updates: PluginUpdate[]): AttentionRow | null {
    const behind = updates.filter((u) => u.latest_version && u.online_hosts_behind > 0);
    const [first] = behind;
    if (!first) return null;

    const away = first.hosts_behind - first.online_hosts_behind;
    return {
        key: "plugins",
        tone: "info",
        title: t("overview:attention.pluginsBehind", { count: behind.length }),
        ...(behind.length === 1
            ? {
                  code: first.plugin_id,
                  detail: t(away > 0 ? "overview:attention.behindSomeOffline" : "overview:attention.behind", {
                      count: first.hosts_behind,
                      version: first.latest_version!,
                      offline: away,
                  }),
              }
            : {
                  detail: t("overview:attention.sentence", {
                      what: listWords(shorten(behind.map((u) => u.plugin_id), behind.length)),
                  }),
              }),
        action: { label: t("overview:attention.reviewUpgrades"), upgrade: behind },
    };
}

const NAMES = 3;

function shorten(all: string[], total: number): string[] {
    const shown = all.slice(0, NAMES);
    return total > shown.length ? [...shown, t("overview:attention.more", { n: total - shown.length })] : shown;
}

function names(hosts: HostRef[], total: number): string {
    return listWords(shorten(hosts.map((h) => hostName({ id: h.id, hostname: h.hostname, primary_alias: h.alias })), total));
}
