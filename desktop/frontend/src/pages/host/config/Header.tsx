import { RefreshCw, KeyRound } from "lucide-react";


import { font, palette, space } from "../../../layout/theme";
import type { HostConfigAudit } from "../../../lib/api";
import { fromNow } from "../../../lib/time";

import { RISKS, riskTone } from "./riskTone";
import { severityTone } from "@/lib/severity";
import { Badge } from "@/components/ui/badge";
import { HostActionButton } from "../HostContext";
import { useT } from "@/i18n";

interface Props {
    audit: HostConfigAudit | null | undefined;
    isAnyRunning: boolean;
    onReauditAll: () => void;
}

// Header is the persistent top strip of the Config tab. Three jobs:
//   1. Identify the surface (icon + "Configuration audit" label) so a
//      first-time visitor knows they're not in the security tab.
//   2. Show the most recent audit's wall-clock + risk histogram so
//      the operator gets the headline number at a glance.
//   3. Provide the single "Re-audit" affordance that triggers a fresh
//      full audit. Disabled while any audit (full or partial) is
//      running — partial-row reruns are wired via the auditor list.
export function Header({ audit, isAnyRunning, onReauditAll }: Props) {
    const t = useT();
    const counts = audit?.risk_counts ?? { high: 0, medium: 0, low: 0, info: 0 };
    const total = counts.high + counts.medium + counts.low + counts.info;

    return (
        <div
            style={{
                display: "flex",
                alignItems: "center",
                gap: space[3],
                paddingBottom: space[2],
                borderBottom: `1px solid ${palette.border}`,
            }}
        >
            <KeyRound className="size-4" style={{ color: palette.warning }} />
            <strong style={{ fontSize: font.size.base, color: palette.textPrimary }}>
                {t("host:config.title")}
            </strong>

            {audit ? (
                <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    {t("host:config.lastRun", { time: fromNow(new Date(audit.started_at_unix * 1000)) })}
                </span>
            ) : (
                <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    {t("host:config.notYet")}
                </span>
            )}

            {audit && total > 0 && (
                <div style={{ display: "inline-flex", gap: 6 }}>
                    {RISKS.map(
                        (r) =>
                            counts[r] > 0 && (
                                <Badge key={r} tone={severityTone(r)}>
                                    {riskTone(r).label} {counts[r]}
                                </Badge>
                            ),
                    )}
                </div>
            )}
            {audit && total === 0 && (
                <Badge tone="success">{t("host:config.clean")}</Badge>
            )}

            <span style={{ flex: 1 }} />

            <HostActionButton
                needs="hosts:scan"
                type="button"
                size="sm"
                variant="outline"
                onClick={onReauditAll}
                loading={isAnyRunning}
            >
                <RefreshCw />
                {t(isAnyRunning ? "host:config.running" : audit ? "host:config.again" : "host:config.run")}
            </HostActionButton>
        </div>
    );
}

export default Header;
