import type { Tone } from "@/layout/theme";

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
