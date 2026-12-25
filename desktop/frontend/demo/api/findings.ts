import type * as api from "@/lib/api/schema.gen";

import type { Severity } from "@/lib/api";

/** What the server says of its findings, in English; the pages have the other languages. */
const loadTexts = () => import("../../../../scripts/finding_texts/english.json").then((m) => m.default.finding as Record<string, { title?: string; description?: string; remediation?: string }>);

export interface Found {
    id: string;
    severity: Severity;
    /** Where it is, as the check reports it. */
    evidence: string;
    confidence?: api.InventoryFinding["confidence"];
}

/** The texts of a finding; "cloud.aws.jwt" has the title of "*.jwt" and the rest of "cloud.aws.*". */
export async function textsOf(id: string) {
    const texts = await loadTexts();
    const [kind, name] = [id.slice(0, id.lastIndexOf(".")), id.slice(id.lastIndexOf(".") + 1)];
    const { title = "", description = "", remediation = "" } = { ...texts[`*.${name}`], ...texts[`${kind}.*`], ...texts[id] };
    const named = (text: string) => text.replaceAll("{}", name);
    return { title: named(title), description: named(description), remediation };
}

export const finding = async ({ id, severity, evidence, confidence = "high" }: Found): Promise<api.InventoryFinding> => ({ check_id: id, severity, confidence, evidence, ...(await textsOf(id)) });

const ORDER: Severity[] = ["critical", "high", "medium", "low", "info"];
export const bySeverity = (a: { severity: Severity }, b: { severity: Severity }) => ORDER.indexOf(a.severity) - ORDER.indexOf(b.severity);

export function countSeverities(all: { severity?: Severity }[]): api.SeverityCounts {
    const counts = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
    for (const { severity } of all) if (severity) counts[severity]++;
    return counts;
}
