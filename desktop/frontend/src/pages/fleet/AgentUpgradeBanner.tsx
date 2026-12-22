import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowUpCircle, ChevronDown, ChevronRight } from "lucide-react";
import { toast } from "sonner";

import StatusDot from "../../components/StatusDot";
import StatusPill from "../../components/StatusPill";
import { font, palette, radius, space } from "../../layout/theme";
import {
    type AgentUpgradeBatch,
    type AgentUpgradeSummary,
    type BulkAgentUpgradeRequest,
    startBulkAgentUpgrade,
} from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { qk } from "../../lib/queryKeys";
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";

import { plural, upgradeReasons, useAgentUpgradeSummary } from "./agentUpgrades";
import { BatchProgress, useUpgradeBatch } from "./bulk/UpgradeBatchProgress";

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

    const startMu = useMutation<AgentUpgradeBatch, Error, BulkAgentUpgradeRequest>({
        mutationFn: (body) => startBulkAgentUpgrade(projectID, body),
        onSuccess: (b) => {
            qc.setQueryData(qk.agentUpgradeBatch(projectID, b.id), b);
            setBatchID(b.id);
            setSelected(new Set());
            setExpanded(false);
        },
        onError: (e) => toast.error(`Bulk upgrade: ${humanizeError(e)}`),
        onSettled: () => setConfirm(null),
    });

    // Polls the batch; when it finishes, says so once and refreshes
    // what it changed.
    const batch = useUpgradeBatch(projectID, batchID);

    if (!summary) return null;
    if (summary.affected_hosts === 0 && !batchID) return null;

    const running = !!batchID && !batch?.done;
    const latest = summary.latest_agent_version || undefined;
    const request = (body: BulkAgentUpgradeRequest) =>
        startMu.mutate({ ...body, target_version: latest, channel: "stable" });

    return (
        <div
            data-testid="agent-upgrade-banner"
            style={{
                margin: `${space[3]} ${space[8]} 0`,
                padding: `${space[3]} ${space[4]}`,
                border: `1px solid ${palette.warning}`,
                borderRadius: radius.md,
                color: palette.textPrimary,
                fontSize: font.size.sm,
                display: "flex",
                flexDirection: "column",
                gap: space[3],
            }}
        >
            {summary.affected_hosts > 0 && (
                <div style={{ display: "flex", alignItems: "center", gap: space[3] }}>
                    <span style={{ color: palette.warning, display: "inline-flex" }}>
                        <ArrowUpCircle className="size-4" />
                    </span>
                    <div style={{ flex: 1, lineHeight: 1.4 }}>
                        <div style={{ fontWeight: 500 }} data-testid="agent-upgrade-headline">
                            {headline(summary)}
                        </div>
                        <div style={{ color: palette.textSecondary, marginTop: 2, fontSize: font.size.xs }}>
                            {detailLine(summary)}
                        </div>
                    </div>
                    <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setExpanded((v) => !v)}
                        data-testid="agent-upgrade-toggle"
                    >
                        {expanded ? (
                            <ChevronDown className="size-3.5" />
                        ) : (
                            <ChevronRight className="size-3.5" />
                        )}
                        {expanded ? "Hide hosts" : "Show hosts"}
                    </Button>
                    <Button
                        size="sm"
                        onClick={() => setConfirm("all")}
                        disabled={running || startMu.isPending || summary.online_affected_hosts === 0}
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
                    disabled={running || startMu.isPending}
                />
            )}

            {batchID && batch && (
                <BatchProgress batch={batch} onDismiss={() => setBatchID(null)} />
            )}

            <AlertDialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>
                            {confirm === "all"
                                ? `Upgrade ${plural(summary.online_affected_hosts, "agent")}${latest ? ` to ${latest}` : ""}?`
                                : `Upgrade ${plural(selected.size, "selected agent")}${latest ? ` to ${latest}` : ""}?`}
                        </AlertDialogTitle>
                        <AlertDialogDescription>
                            Each agent fetches the signed manifest, verifies it, replaces its
                            binary and restarts under the new build; a few run at a time.
                            Offline hosts are skipped. Once an agent is back, the server
                            installs the plugin versions held back from it.
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={startMu.isPending}>Cancel</AlertDialogCancel>
                        <AlertDialogAction
                            disabled={startMu.isPending}
                            data-testid="agent-upgrade-confirm"
                            onClick={(e) => {
                                e.preventDefault();
                                if (confirm === "all") request({ all_affected: true });
                                else request({ agent_ids: [...selected] });
                            }}
                        >
                            {startMu.isPending ? "Starting…" : "Upgrade"}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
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
                    <StatusDot status={h.online ? "online" : "offline"} />
                    <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ display: "flex", gap: space[2], alignItems: "center" }}>
                            <span style={{ fontWeight: 500 }}>{h.hostname || h.agent_id}</span>
                            <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                                {h.build_version || "unknown build"}
                            </span>
                            {!h.online && <StatusPill tone="neutral">offline</StatusPill>}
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
