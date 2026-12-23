import { ShieldAlert, ShieldCheck } from "lucide-react";
import { useT } from "@/i18n";

import { palette } from "../../layout/theme";
import type { SeverityCounts } from "../../lib/api";
import { fromNow } from "../../lib/time";
import { severityTone } from "@/lib/severity";
import { Badge } from "@/components/ui/badge";

interface Props {
    counts?: SeverityCounts | null;
    scannedAtUnix?: number;
    // Compact mode strips the count text and renders just the icon
    // pill — used on dense surfaces (HostCard) where horizontal space
    // is tight. The full card view passes false for the inline tab
    // header.
    compact?: boolean;
}

// The latest scan of a host: a check when it is clean, else a pill with the worst severity.
// Nothing when it was never scanned.
export default function SecurityBadge({ counts, scannedAtUnix, compact = false }: Props) {
    const t = useT();

    if (!counts) return null;

    const worst = pickWorst(counts);
    const scannedAt =
        scannedAtUnix && scannedAtUnix > 0
            ? new Date(scannedAtUnix * 1000)
            : null;

    if (!worst) {
        // Scanned, clean. Keep the pill small + green so it reads as a
        // pass at a glance.
        const tip = [
            t("security:indicator.clean"),
            scannedAt ? t("security:lastScanned", { when: fromNow(scannedAt) }) : null,
        ]
            .filter(Boolean)
            .join(" — ");
        return (
            <span
                title={tip}
                aria-label={tip}
                style={{
                    display: "inline-flex",
                    alignItems: "center",
                    color: palette.success,
                    flexShrink: 0,
                }}
            >
                <ShieldCheck className="size-3.5" />
            </span>
        );
    }

    const tip = [
        t("security:indicator.tooltip", {
            critical: counts.critical,
            high: counts.high,
            medium: counts.medium,
        }),
        scannedAt ? t("security:lastScanned", { when: fromNow(scannedAt) }) : null,
    ]
        .filter(Boolean)
        .join(" — ");

    return (
        <Badge tone={severityTone(worst.severity)} title={tip} aria-label={tip}>
            <ShieldAlert />
            {compact ? worst.count : t(`hosts:worst.${worst.severity}`, { n: worst.count })}
        </Badge>
    );
}

// Info findings are not worth a badge on the host.
const WORST_FIRST = ["critical", "high", "medium", "low"] as const;

function pickWorst(counts: SeverityCounts) {
    const severity = WORST_FIRST.find((s) => counts[s] > 0);
    return severity && { severity, count: counts[severity] };
}
