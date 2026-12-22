// Single source of truth for risk → colour/label mapping. Lifted into
// its own module so every component (Header chips, LeakRow badge,
// auditor checklist) renders the same colours; changing the
// vocabulary or the palette here updates the whole tab.

import { tones } from "@/layout/theme";
import type { Risk } from "../../../lib/api";

export const RISKS: Risk[] = ["high", "medium", "low", "info"];

interface RiskTone {
    label: string;
    fg: string;
    bg: string;
    /** order index, lower = higher risk; used by sort comparators. */
    rank: number;
}

const TONE: Record<Risk, RiskTone> = {
    high: { label: "High", ...tones.danger, rank: 0 },
    medium: { label: "Medium", ...tones.warning, rank: 1 },
    low: { label: "Low", ...tones.neutral, rank: 2 },
    info: { label: "Info", ...tones.info, rank: 3 },
};

export function riskTone(risk: Risk): RiskTone {
    return TONE[risk] ?? TONE.info;
}

export function compareRisk(a: Risk, b: Risk): number {
    return riskTone(a).rank - riskTone(b).rank;
}
