import type { InventoryRedaction, Severity } from "./hosts";

// What the views of the inventory kinds with findings have in common.

export interface InventoryFinding {
    check_id: string;
    severity: Severity;
    // high: the host itself says so; medium: worked out; low: an assumed
    // default.
    confidence: "high" | "medium" | "low";
    title: string;
    description: string;
    // One place per line.
    evidence: string;
    remediation: string;
}

/** What the stored collection of a kind covers. */
export interface InventoryHead {
    // False before the first collection; the rest is then empty.
    collected: boolean;
    collected_at_unix?: number;
    // Something on the host is not covered.
    incomplete: boolean;
    incomplete_reasons?: string[];
}

export interface ValueRedaction {
    redaction: InventoryRedaction;
    masked_values?: number;
}

/** Something that could not be read or understood. */
export interface InventoryWarning {
    code: string;
    path: string;
    line?: number;
    message: string;
}
