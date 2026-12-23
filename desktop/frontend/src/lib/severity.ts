import type { Tone } from "@/layout/theme";
import type { Severity, SeverityCounts } from "@/lib/api";
import { word } from "@/i18n";

const TONES: Record<string, Tone> = {
    critical: "critical",
    high: "danger",
    medium: "warning",
    low: "neutral",
    info: "info",
};

// severityTone is the badge tone of a severity or risk level, the same for
// security findings, config leaks, file capabilities and plugin permissions.
export function severityTone(level: string): Tone {
    return TONES[level.toLowerCase()] ?? "neutral";
}

/** A severity in the words of the user: "high". */
export const severityLabel = (level: string) => word("common:severity", level);

/** The severities to choose from, the worst first. */
export const severityOptions = () =>
    (["critical", "high", "medium", "low", "info"] satisfies Severity[]).map((value) => ({ value, label: severityLabel(value) }));

const WORST_FIRST = ["critical", "high", "medium", "low"] as const;

// worstSeverity is the worst one that occurs; info does not count.
export function worstSeverity(counts?: Partial<Record<string, number>> | null) {
    return WORST_FIRST.find((s) => (counts?.[s] ?? 0) > 0);
}

// openFindings counts what needs a decision (info does not) and takes the
// tone of the worst.
export function openFindings(counts?: SeverityCounts | null): { count: number; tone: Tone } {
    const count = WORST_FIRST.reduce((sum, s) => sum + (counts?.[s] ?? 0), 0);
    const worst = worstSeverity(counts && { ...counts });
    return { count, tone: worst === "critical" ? "danger" : severityTone(worst ?? "info") };
}
