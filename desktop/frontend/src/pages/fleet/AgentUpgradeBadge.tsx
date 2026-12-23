import type { AgentUpgradeHost } from "../../lib/api";

import { upgradeReasons } from "./upgradeTexts";
import { useT } from "@/i18n";

// AgentUpgradeBadge marks a host whose agent needs an upgrade (#408): its
// build trails the current one, or plugin versions are held back from it.
// The reasons are in the hover title.
export default function AgentUpgradeBadge({
    row,
    latest,
}: {
    row: AgentUpgradeHost | undefined;
    latest: string | undefined;
}) {
    const t = useT();
    if (!row) return null;
    return (
        <span
            data-testid={`agent-upgrade-badge-${row.host_id}`}
            title={upgradeReasons(t, row, latest).join("\n")}
            className="text-xs text-info"
        >
            {t("hosts:upgrades.available")}
        </span>
    );
}
