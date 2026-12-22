import { useQuery } from "@tanstack/react-query";

import {
    type AgentUpgradeHost,
    type AgentUpgradeSummary,
    getAgentUpgradeSummary,
} from "../../lib/api";
import { qk } from "../../lib/queryKeys";

/**
 * The project's "which hosts need an agent upgrade" summary (#408).
 * One query key shared by the banner, the table and the cards, so the
 * fleet page fetches it once. Refreshed every 30s: blocks appear and
 * clear as agents reconnect, not on operator action.
 */
export function useAgentUpgradeSummary(projectID: string) {
    return useQuery<AgentUpgradeSummary>({
        queryKey: qk.agentUpgradeSummary(projectID),
        queryFn: () => getAgentUpgradeSummary(projectID),
        enabled: !!projectID,
        refetchInterval: 30_000,
    });
}

/** Affected hosts keyed by host id, for annotating host rows. */
export function upgradeRowsByHostID(
    summary: AgentUpgradeSummary | undefined,
): Map<string, AgentUpgradeHost> {
    const out = new Map<string, AgentUpgradeHost>();
    for (const h of summary?.hosts ?? []) out.set(h.host_id, h);
    return out;
}

/** One line per reason the host needs an upgrade, for hovers and lists. */
export function upgradeReasons(
    row: AgentUpgradeHost,
    latest: string | undefined,
): string[] {
    const lines: string[] = [];
    if (row.outdated) {
        lines.push(
            `agent ${row.build_version || "unknown"} is older than ${latest || "the current build"}`,
        );
    }
    for (const b of row.blocks) {
        lines.push(`${b.plugin_id}@${b.version} held back: ${b.reason}`);
    }
    return lines;
}

/** What an upgrade does to an agent, for its confirmation. */
export const UPGRADE_STEPS =
    "Each agent fetches the signed manifest, verifies it, replaces its binary and restarts under the new build; a few run at a time. Offline hosts are not upgraded.";

export function plural(n: number, one: string, many = `${one}s`): string {
    return `${n} ${n === 1 ? one : many}`;
}
