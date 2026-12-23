import { useState } from "react";
import { ArrowUpCircle, ChevronDown, ChevronRight } from "lucide-react";

import StatusDot from "../../components/StatusDot";
import { font, palette, space } from "../../layout/theme";
import {
    type AgentUpgradeSummary,
    type BulkAgentUpgradeRequest,
    startBulkAgentUpgrade,
} from "../../lib/api";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";

import RC1AgentNote from "./RC1AgentNote";
import { useAgentUpgradeSummary } from "./agentUpgrades";
import { upgradeReasons } from "./upgradeTexts";
import { Badge } from "@/components/ui/badge";
import ConfirmDialog from "@/components/ConfirmDialog";
import { useAccess } from "@/lib/useAccess";
import { useOpenTask } from "@/pages/tasks/useOpenTask";
import { Alert } from "@/components/ui/alert";
import { type T, useT } from "@/i18n";

// AgentUpgradeBanner is the fleet-level answer to "which agents are
// too old for the current plugins?" (#408). It sits above the host
// list, says how many hosts need an agent upgrade and how many plugin
// updates are waiting on it, expands to the per-host reasons, and
// for who may upgrade agents starts a bulk upgrade of the selected hosts or all
// affected ones, whose task page takes over. Hidden when nothing is
// affected.
//
// After an upgrade the agent reconnects and the server installs the
// held-back plugins by itself, so the banner empties on its own as the
// summary refetches.
export default function AgentUpgradeBanner({ projectID }: { projectID: string }) {
    const t = useT();
    const mayUpgrade = useAccess(projectID).can("hosts:upgrade");
    const openTask = useOpenTask();
    const { data: summary } = useAgentUpgradeSummary(projectID);
    const [expanded, setExpanded] = useState(false);
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [confirm, setConfirm] = useState<null | "all" | "selected">(null);

    if (!summary || summary.affected_hosts === 0) return null;

    const latest = summary.latest_agent_version || undefined;
    async function start(body: BulkAgentUpgradeRequest) {
        openTask(await startBulkAgentUpgrade(projectID, { ...body, target_version: latest, channel: "stable" }));
    }

    return (
        <div data-testid="agent-upgrade-banner" className="grid gap-3 [&:not(:has(>*))]:hidden">
            <Alert
                tone="warning"
                icon={<ArrowUpCircle className="text-warning" />}
                title={<span data-testid="agent-upgrade-headline">{headline(t, summary)}</span>}
                action={
                    <div className="flex gap-2">
                        <Button
                            size="sm"
                            variant="outline"
                            aria-expanded={expanded}
                            onClick={() => setExpanded((v) => !v)}
                            data-testid="agent-upgrade-toggle"
                        >
                            {expanded ? <ChevronDown /> : <ChevronRight />}
                            {expanded ? t("hosts:upgrades.hide") : t("hosts:upgrades.show")}
                        </Button>
                        {mayUpgrade && (
                            <Button
                                size="sm"
                                onClick={() => setConfirm("all")}
                                disabled={summary.online_affected_hosts === 0}
                                title={summary.online_affected_hosts === 0 ? t("hosts:upgrades.noneOnline") : undefined}
                                data-testid="agent-upgrade-all"
                            >
                                {t("hosts:upgrades.all")}
                            </Button>
                        )}
                    </div>
                }
            >
                {detailLine(t, summary)}
            </Alert>

            {expanded && (
                <HostList
                    summary={summary}
                    selected={selected}
                    onToggle={(agentID) =>
                        setSelected((prev) => {
                            const next = new Set(prev);
                            if (next.has(agentID)) next.delete(agentID);
                            else next.add(agentID);
                            return next;
                        })
                    }
                    onUpgradeSelected={() => setConfirm("selected")}
                    mayUpgrade={mayUpgrade}
                />
            )}

            <ConfirmDialog
                open={confirm !== null}
                onOpenChange={(o) => !o && setConfirm(null)}
                title={
                    confirm === "all"
                        ? upgradeAll(t, summary.online_affected_hosts, latest)
                        : upgradeSelected(t, selected.size, latest)
                }
                description={
                    <>
                        {t("hosts:upgrades.steps")}
                        {t("common:space")}
                        {t("hosts:upgrades.then")}
                        <RC1AgentNote builds={summary.hosts.map((h) => h.build_version)} />
                    </>
                }
                confirmLabel={t("hosts:upgrades.do")}
                onConfirm={() =>
                    start(confirm === "all" ? { all_affected: true } : { agent_ids: [...selected] })
                }
            />
        </div>
    );
}

// The version is not always known.
const upgradeAll = (t: T, count: number, version?: string) =>
    version ? t("hosts:upgrades.confirmAllTo", { count, version }) : t("hosts:upgrades.confirmAll", { count });
const upgradeSelected = (t: T, count: number, version?: string) =>
    version ? t("hosts:upgrades.confirmSelectedTo", { count, version }) : t("hosts:upgrades.confirmSelected", { count });

function headline(t: T, s: AgentUpgradeSummary): string {
    if (s.held_back_hosts > 0) {
        const updates = t("hosts:upgrades.pluginUpdates", { count: s.held_back_plugin_count });
        return t("hosts:upgrades.heldBackHosts", { count: s.held_back_hosts, updates });
    }
    return t("hosts:upgrades.outdatedHosts", { count: s.outdated_hosts ?? 0, version: String(s.latest_agent_version) });
}

function detailLine(t: T, s: AgentUpgradeSummary): string {
    const parts: string[] = [];
    if (s.held_back_hosts > 0 && s.outdated_hosts > 0) {
        parts.push(t("hosts:upgrades.older", { count: s.outdated_hosts, version: String(s.latest_agent_version) }));
    }
    const offline = s.affected_hosts - s.online_affected_hosts;
    parts.push(t("hosts:online", { n: s.online_affected_hosts ?? 0 }));
    if (offline > 0) parts.push(t("hosts:upgrades.offline", { n: offline }));
    return parts.join(" · ");
}

function HostList({
    summary,
    selected,
    onToggle,
    onUpgradeSelected,
    mayUpgrade,
}: {
    summary: AgentUpgradeSummary;
    selected: Set<string>;
    onToggle: (agentID: string) => void;
    onUpgradeSelected: () => void;
    /** Whether the caller may upgrade them. */
    mayUpgrade: boolean;
}) {
    const t = useT();
    const latest = summary.latest_agent_version || undefined;
    return (
        <div data-testid="agent-upgrade-hosts" style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
            {summary.hosts.map((h) => (
                <label
                    key={h.agent_id}
                    data-testid={`agent-upgrade-host-${h.agent_id}`}
                    style={{
                        display: "flex",
                        alignItems: "flex-start",
                        gap: space[2],
                        padding: `${space[2]} 0`,
                        borderTop: `1px solid ${palette.border}`,
                        cursor: mayUpgrade && h.online ? "pointer" : "default",
                    }}
                >
                    {mayUpgrade && (
                        <Checkbox
                            checked={selected.has(h.agent_id)}
                            disabled={!h.online}
                            onCheckedChange={() => onToggle(h.agent_id)}
                            aria-label={t("hosts:upgrades.select", { host: h.hostname || h.agent_id })}
                        />
                    )}
                    <StatusDot tone={h.online ? "success" : "neutral"} />
                    <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ display: "flex", gap: space[2], alignItems: "center" }}>
                            <span style={{ fontWeight: 500 }}>{h.hostname || h.agent_id}</span>
                            <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                                {h.build_version || t("hosts:unknownBuild")}
                            </span>
                            {!h.online && <Badge tone="neutral">{t("hosts:offlineBadge")}</Badge>}
                        </div>
                        <ul style={{ margin: "2px 0 0", paddingLeft: 16, color: palette.textSecondary, fontSize: font.size.xs }}>
                            {upgradeReasons(t, h, latest).map((r) => (
                                <li key={r}>{r}</li>
                            ))}
                        </ul>
                    </div>
                </label>
            ))}
            {mayUpgrade && (
                <Button
                    size="sm"
                    variant="outline"
                    className="self-end"
                    disabled={selected.size === 0}
                    onClick={onUpgradeSelected}
                    data-testid="agent-upgrade-selected"
                >
                    {t("hosts:upgrades.selected", { n: selected.size })}
                </Button>
            )}
        </div>
    );
}
