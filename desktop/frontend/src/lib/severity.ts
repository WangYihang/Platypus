import type { Tone } from "@/layout/theme";
import type { SeverityCounts } from "@/lib/api";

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

const WORST_FIRST = ["critical", "high", "medium", "low"] as const;

// openFindings counts what needs a decision (info does not) and takes the
// tone of the worst.
export function openFindings(counts?: SeverityCounts | null): { count: number; tone: Tone } {
    const count = WORST_FIRST.reduce((sum, s) => sum + (counts?.[s] ?? 0), 0);
    const worst = WORST_FIRST.find((s) => (counts?.[s] ?? 0) > 0);
    return { count, tone: worst === "critical" ? "danger" : severityTone(worst ?? "info") };
}
