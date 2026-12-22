import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowUpCircle, ChevronDown, ChevronRight } from "lucide-react";

import StatusDot from "../../components/StatusDot";
import { font, palette, space } from "../../layout/theme";
import {
    type AgentUpgradeSummary,
    type BulkAgentUpgradeRequest,
    startBulkAgentUpgrade,
} from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";

import { plural, upgradeReasons, useAgentUpgradeSummary } from "./agentUpgrades";
import { BatchProgress, useUpgradeBatch } from "./bulk/UpgradeBatchProgress";
import { Badge } from "@/components/ui/badge";
import ConfirmDialog from "@/components/ConfirmDialog";
import { Alert } from "@/components/ui/alert";

// AgentUpgradeBanner is the fleet-level answer to "which agents are
// too old for the current plugins?" (#408). It sits above the host
// list, says how many hosts need an agent upgrade and how many plugin
// updates are waiting on it, expands to the per-host reasons, and
// runs a bulk upgrade — of the selected hosts or all affected ones —
// with per-host progress. Hidden when nothing is affected and no
// batch is on screen.
//
// After an upgrade the agent reconnects and the server installs the
// held-back plugins by itself, so the banner empties on its own as the
// summary refetches.
export default function AgentUpgradeBanner({ projectID }: { projectID: string }) {
    const qc = useQueryClient();
    const { data: summary } = useAgentUpgradeSummary(projectID);
    const [expanded, setExpanded] = useState(false);
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [confirm, setConfirm] = useState<null | "all" | "selected">(null);
    const [batchID, setBatchID] = useState<string | null>(null);

    // Polls the batch; when it finishes, says so once and refreshes
    // what it changed.
    const batch = useUpgradeBatch(projectID, batchID);

    if (!summary) return null;
    if (summary.affected_hosts === 0 && !batchID) return null;

    const running = !!batchID && !batch?.done;
    const latest = summary.latest_agent_version || undefined;
    async function start(body: BulkAgentUpgradeRequest) {
        const b = await startBulkAgentUpgrade(projectID, {
            ...body,
            target_version: latest,
            channel: "stable",
        });
        qc.setQueryData(qk.agentUpgradeBatch(projectID, b.id), b);
        setBatchID(b.id);
        setSelected(new Set());
        setExpanded(false);
    }

    return (
        <div data-testid="agent-upgrade-banner" className="grid gap-3 [&:not(:has(>*))]:hidden">
            {summary.affected_hosts > 0 && (
                <Alert
                    tone="warning"
                    icon={<ArrowUpCircle className="text-warning" />}
                    title={<span data-testid="agent-upgrade-headline">{headline(summary)}</span>}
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
                                {expanded ? "Hide hosts" : "Show hosts"}
                            </Button>
                            <Button
                                size="sm"
                                onClick={() => setConfirm("all")}
                                disabled={running || summary.online_affected_hosts === 0}
                                title={
                                    summary.online_affected_hosts === 0
                                        ? "No affected host is online"
                                        : undefined
                                }
                                data-testid="agent-upgrade-all"
                            >
                                Upgrade all affected
                            </Button>
                        </div>
                    }
                >
                    {detailLine(summary)}
                </Alert>
            )}

            {expanded && summary.affected_hosts > 0 && (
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
                    disabled={running}
                />
            )}

            {batchID && batch && (
                <BatchProgress batch={batch} onDismiss={() => setBatchID(null)} />
            )}

            <ConfirmDialog
                open={confirm !== null}
                onOpenChange={(o) => !o && setConfirm(null)}
                title={`Upgrade ${
                    confirm === "all"
                        ? plural(summary.online_affected_hosts, "agent")
                        : plural(selected.size, "selected agent")
                }${latest ? ` to ${latest}` : ""}?`}
                description="Each agent fetches the signed manifest, verifies it, replaces its binary and restarts under the new build; a few run at a time. Offline hosts are skipped. Once an agent is back, the server installs the plugin versions held back from it."
                confirmLabel="Upgrade"
                onConfirm={() =>
                    start(confirm === "all" ? { all_affected: true } : { agent_ids: [...selected] })
                }
            />
        </div>
    );
}

function headline(s: AgentUpgradeSummary): string {
    if (s.held_back_hosts > 0) {
        return `${plural(s.held_back_hosts, "host")} need${s.held_back_hosts === 1 ? "s" : ""} an agent upgrade to receive ${plural(s.held_back_plugin_count, "plugin update")}`;
    }
    return `${plural(s.outdated_hosts, "host")} run${s.outdated_hosts === 1 ? "s" : ""} an agent older than ${s.latest_agent_version}`;
}

function detailLine(s: AgentUpgradeSummary): string {
    const parts: string[] = [];
    if (s.held_back_hosts > 0 && s.outdated_hosts > 0) {
        parts.push(`${plural(s.outdated_hosts, "host")} older than ${s.latest_agent_version}`);
    }
    const offline = s.affected_hosts - s.online_affected_hosts;
    parts.push(`${s.online_affected_hosts} online`);
    if (offline > 0) parts.push(`${offline} offline (skipped by an upgrade)`);
    return parts.join(" · ");
}

function HostList({
    summary,
    selected,
    onToggle,
    onUpgradeSelected,
    disabled,
}: {
    summary: AgentUpgradeSummary;
    selected: Set<string>;
    onToggle: (agentID: string) => void;
    onUpgradeSelected: () => void;
    disabled: boolean;
}) {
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
                        cursor: h.online ? "pointer" : "default",
                    }}
                >
                    <Checkbox
                        checked={selected.has(h.agent_id)}
                        disabled={!h.online || disabled}
                        onCheckedChange={() => onToggle(h.agent_id)}
                        aria-label={`Select ${h.hostname || h.agent_id}`}
                    />
                    <StatusDot tone={h.online ? "success" : "neutral"} />
                    <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ display: "flex", gap: space[2], alignItems: "center" }}>
                            <span style={{ fontWeight: 500 }}>{h.hostname || h.agent_id}</span>
                            <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                                {h.build_version || "unknown build"}
                            </span>
                            {!h.online && <Badge tone="neutral">offline</Badge>}
                        </div>
                        <ul style={{ margin: "2px 0 0", paddingLeft: 16, color: palette.textSecondary, fontSize: font.size.xs }}>
                            {upgradeReasons(h, latest).map((r) => (
                                <li key={r}>{r}</li>
                            ))}
                        </ul>
                    </div>
                </label>
            ))}
            <div style={{ display: "flex", justifyContent: "flex-end" }}>
                <Button
                    size="sm"
                    variant="outline"
                    disabled={disabled || selected.size === 0}
                    onClick={onUpgradeSelected}
                    data-testid="agent-upgrade-selected"
                >
                    Upgrade selected ({selected.size})
                </Button>
            </div>
        </div>
    );
}
