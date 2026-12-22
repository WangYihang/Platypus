import { useEffect, useMemo, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { toast } from "sonner";

import StatusPill from "@/components/StatusPill";
import { font, palette, space } from "@/layout/theme";
import { type AgentUpgradeBatch, type AgentUpgradeBatchItem, getAgentUpgradeBatch } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

const BATCH_POLL_MS = 1500;

// The progress of a bulk agent upgrade (#408), shared by the upgrade
// banner and the bulk-by-tag upgrade dialog (#502).

/**
 * Polls batch batchID until it is done; then toasts the outcome once
 * and refreshes the host list and the upgrade summary.
 */
export function useUpgradeBatch(projectID: string, batchID: string | null): AgentUpgradeBatch | undefined {
    const qc = useQueryClient();
    const query = useQuery<AgentUpgradeBatch>({
        queryKey: qk.agentUpgradeBatch(projectID, batchID ?? ""),
        queryFn: () => getAgentUpgradeBatch(projectID, batchID as string),
        enabled: !!batchID,
        refetchInterval: (q) => (q.state.data?.done ? false : BATCH_POLL_MS),
    });
    const batch = batchID ? query.data : undefined;

    const announced = useRef<string | null>(null);
    useEffect(() => {
        if (!batch?.done || announced.current === batch.id) return;
        announced.current = batch.id;
        const c = countStates(batch.items);
        const parts = [`${c.exited} upgraded`];
        if (c.failed) parts.push(`${c.failed} failed`);
        if (c.skipped) parts.push(`${c.skipped} skipped`);
        (c.failed ? toast.warning : toast.success)(`Agent upgrade finished: ${parts.join(", ")}`);
        void qc.invalidateQueries({ queryKey: qk.agentUpgradeSummary(projectID) });
        void qc.invalidateQueries({ queryKey: qk.hosts(projectID) });
    }, [batch, projectID, qc]);
    return batch;
}

const stateTone: Record<AgentUpgradeBatchItem["state"], "neutral" | "success" | "warning" | "danger" | "info"> = {
    queued: "neutral",
    running: "info",
    exited: "success",
    failed: "danger",
    in_progress: "warning",
    skipped_offline: "neutral",
    skipped_busy: "neutral",
    error: "danger",
};

const stateLabel: Record<AgentUpgradeBatchItem["state"], string> = {
    queued: "queued",
    running: "upgrading",
    exited: "upgraded, restarting",
    failed: "failed",
    in_progress: "still running",
    skipped_offline: "skipped: offline",
    skipped_busy: "skipped: already upgrading",
    error: "error",
};

export function countStates(items: AgentUpgradeBatchItem[]) {
    let exited = 0;
    let failed = 0;
    let skipped = 0;
    let finished = 0;
    for (const it of items) {
        if (it.state === "exited") exited++;
        if (it.state === "failed" || it.state === "error") failed++;
        if (it.state === "skipped_offline" || it.state === "skipped_busy") skipped++;
        if (it.state !== "queued" && it.state !== "running") finished++;
    }
    return { exited, failed, skipped, finished };
}

export function BatchProgress({ batch, onDismiss }: { batch: AgentUpgradeBatch; onDismiss?: () => void }) {
    const c = useMemo(() => countStates(batch.items), [batch.items]);
    return (
        <div data-testid="agent-upgrade-batch" style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
            <div style={{ display: "flex", alignItems: "center", gap: space[2] }}>
                <span style={{ flex: 1, fontWeight: 500 }} data-testid="agent-upgrade-batch-status">
                    {batch.done
                        ? `Upgrade finished: ${c.exited} upgraded, ${c.failed} failed, ${c.skipped} skipped`
                        : `Upgrading agents: ${c.finished} of ${batch.items.length} done (up to ${batch.max_concurrency} at a time)`}
                </span>
                {batch.done && onDismiss && (
                    <button
                        aria-label="Dismiss"
                        onClick={onDismiss}
                        style={{ background: "none", border: "none", cursor: "pointer", color: palette.textMuted, display: "inline-flex", padding: 4 }}
                    >
                        <X className="size-4" />
                    </button>
                )}
            </div>
            {batch.items.map((it) => (
                <div
                    key={it.agent_id}
                    data-testid={`agent-upgrade-item-${it.agent_id}`}
                    data-state={it.state}
                    style={{ display: "flex", alignItems: "center", gap: space[2], fontSize: font.size.xs }}
                >
                    <span style={{ minWidth: 160 }}>{it.hostname || it.agent_id}</span>
                    <StatusPill tone={stateTone[it.state]}>{stateLabel[it.state]}</StatusPill>
                    <span style={{ color: palette.textMuted }}>
                        {itemDetail(it)}
                    </span>
                </div>
            ))}
        </div>
    );
}

function itemDetail(it: AgentUpgradeBatchItem): string {
    if (it.error_code || it.error_message) {
        return [it.error_code, it.error_message].filter(Boolean).join(": ");
    }
    if (it.state === "running" && it.phase) {
        const pct =
            it.bytes_total && it.bytes_total > 0
                ? ` ${Math.round(((it.bytes_done ?? 0) / it.bytes_total) * 100)}%`
                : "";
        return `${it.phase.replace(/^PHASE_/, "").toLowerCase().replace(/_/g, " ")}${pct}`;
    }
    if (it.resolved_version) return it.resolved_version;
    return "";
}
