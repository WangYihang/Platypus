import type { T } from "@/i18n";
import type { AgentUpgradeHost } from "@/lib/api";
import { spaced } from "@/lib/nouns";

// Apart from agentUpgrades, whose users would otherwise all load these texts.

/** One line per reason the host needs an upgrade, for hovers and lists. */
export function upgradeReasons(t: T, row: AgentUpgradeHost, latest: string | undefined): string[] {
    const lines: string[] = [];
    if (row.outdated) {
        lines.push(
            t("hosts:upgrades.reason.outdated", {
                version: row.build_version || t("hosts:upgrades.reason.unknown"),
                latest: spaced(latest || t("hosts:upgrades.reason.current")),
            }),
        );
    }
    for (const b of row.blocks) {
        lines.push(t("hosts:upgrades.reason.heldBack", { plugin: `${b.plugin_id}@${b.version}`, reason: b.reason }));
    }
    return lines;
}
