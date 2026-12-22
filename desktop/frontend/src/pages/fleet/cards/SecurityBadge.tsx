import { ShieldAlert, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";

import { palette } from "../../../layout/theme";
import type { SeverityCounts } from "../../../lib/api";
import { fromNow } from "../../../lib/time";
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

// SecurityBadge renders one of three states from the host's most-recent
// scan summary:
//
//   counts == null/undefined          → host never scanned, no badge.
//   counts present, every severity 0  → tiny green check ("clean").
//   counts present, any severity > 0  → coloured pill keyed off the
//                                       worst severity present.
//
// The "never scanned" state deliberately renders nothing rather than
// a grey placeholder — it keeps unscanned hosts visually identical to
// pre-feature builds, so adopting persistence doesn't make every
// existing card sprout a "no data" pill on first load.
export default function SecurityBadge({ counts, scannedAtUnix, compact = false }: Props) {
    const { t } = useTranslation("security");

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
            t("indicator.clean"),
            scannedAt ? t("lastScanned", { when: fromNow(scannedAt) }) : null,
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
        t("indicator.tooltip", {
            critical: counts.critical,
            high: counts.high,
            medium: counts.medium,
        }),
        scannedAt ? t("lastScanned", { when: fromNow(scannedAt) }) : null,
    ]
        .filter(Boolean)
        .join(" — ");

    return (
        <Badge tone={severityTone(worst.severity)} title={tip} aria-label={tip}>
            <ShieldAlert />
            {compact ? worst.count : `${worst.label} ${worst.count}`}
        </Badge>
    );
}

// Info findings are not worth a badge on the host.
const WORST_FIRST = [
    { severity: "critical", label: "Crit" },
    { severity: "high", label: "High" },
    { severity: "medium", label: "Med" },
    { severity: "low", label: "Low" },
] as const;

function pickWorst(counts: SeverityCounts) {
    const worst = WORST_FIRST.find(({ severity }) => counts[severity] > 0);
    return worst && { ...worst, count: counts[worst.severity] };
}
