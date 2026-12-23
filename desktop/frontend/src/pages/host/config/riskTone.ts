// Single source of truth for risk → colour/label mapping. Lifted into
// its own module so every component (Header chips, LeakRow badge,
// auditor checklist) renders the same colours; changing the
// vocabulary or the palette here updates the whole tab.

import type { Risk } from "../../../lib/api";
import { t } from "@/i18n";

export const RISKS: Risk[] = ["high", "medium", "low", "info"];

interface RiskTone {
    readonly label: string;
    /** order index, lower = higher risk; used by sort comparators. */
    rank: number;
}

const TONE: Record<Risk, RiskTone> = {
    high: { get label() { return t("security:severity.high"); }, rank: 0 },
    medium: { get label() { return t("security:severity.medium"); }, rank: 1 },
    low: { get label() { return t("security:severity.low"); }, rank: 2 },
    info: { get label() { return t("security:severity.info"); }, rank: 3 },
};

export function riskTone(risk: Risk): RiskTone {
    return TONE[risk] ?? TONE.info;
}

export function compareRisk(a: Risk, b: Risk): number {
    return riskTone(a).rank - riskTone(b).rank;
}
