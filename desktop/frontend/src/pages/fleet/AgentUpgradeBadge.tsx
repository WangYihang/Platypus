import StatusPill from "../../components/StatusPill";
import type { AgentUpgradeHost } from "../../lib/api";

import { upgradeReasons } from "./agentUpgrades";

// AgentUpgradeBadge marks a host row whose agent needs an upgrade
// (#408): plugin versions are held back from it, or its build trails
// the current one. The reasons sit in the hover title so the dense
// fleet table stays one line per host.
export default function AgentUpgradeBadge({
    row,
    latest,
}: {
    row: AgentUpgradeHost | undefined;
    latest: string | undefined;
}) {
    if (!row) return null;
    const held = row.blocks.filter((b) => b.reason.startsWith("needs agent upgrade")).length;
    const label = held > 0 ? `upgrade agent · ${held} held back` : "agent outdated";
    return (
        <span
            data-testid={`agent-upgrade-badge-${row.host_id}`}
            title={upgradeReasons(row, latest).join("\n")}
            style={{ display: "inline-flex" }}
        >
            <StatusPill tone="warning">{label}</StatusPill>
        </span>
    );
}
