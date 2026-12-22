import { ShieldAlert, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";

import { font, palette, radius, space, tones } from "../../../layout/theme";
import type { SeverityCounts } from "../../../lib/api";
import { fromNow } from "../../../lib/time";

type Severity = "critical" | "high" | "medium" | "low" | "info";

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

    const { tone, label, count } = worst;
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
        <span
            title={tip}
            aria-label={tip}
            style={{
                display: "inline-flex",
                alignItems: "center",
                gap: space[1],
                padding: `2px ${space[compact ? 1 : 2]}`,
                borderRadius: radius.pill,
                background: tone.bg,
                color: tone.fg,
                fontSize: font.size.xs,
                fontWeight: 600,
                lineHeight: 1.2,
                flexShrink: 0,
            }}
        >
            <ShieldAlert className="size-3" />
            {compact ? count : `${label} ${count}`}
        </span>
    );
}

// severityTone is the text and fill of a severity, the same on this
// badge, the host's findings and the project's.
export function severityTone(severity: Severity): { fg: string; bg: string } {
    return SEVERITY_TONES[severity];
}

const SEVERITY_TONES: Record<Severity, { fg: string; bg: string }> = {
    critical: { fg: palette.onSolid, bg: palette.dangerSolid },
    high: tones.danger,
    medium: tones.warning,
    low: tones.neutral,
    info: tones.info,
};

function pickWorst(counts: SeverityCounts) {
    if (counts.critical > 0) {
        return {
            tone: severityTone("critical"),
            label: "Crit",
            count: counts.critical,
        };
    }
    if (counts.high > 0) {
        return { tone: severityTone("high"), label: "High", count: counts.high };
    }
    if (counts.medium > 0) {
        return {
            tone: severityTone("medium"),
            label: "Med",
            count: counts.medium,
        };
    }
    if (counts.low > 0) {
        return { tone: severityTone("low"), label: "Low", count: counts.low };
    }
    return null;
}
