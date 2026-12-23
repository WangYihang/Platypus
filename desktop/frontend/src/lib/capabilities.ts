// The capabilities and collections of lib/capabilityData with their texts.

import { t, word } from "@/i18n";
import {
    COLLECTIONS,
    capabilityRisk,
    type CapabilityFamily,
    type CapabilityRisk,
    type CollectionData,
} from "./capabilityData";

export { sortCapabilities } from "./capabilityData";
export type { CapabilityFamily, CapabilityRisk, CollectionID } from "./capabilityData";

export interface CapabilityMeta {
    family: CapabilityFamily;
    label: string;
    risk: CapabilityRisk;
    summary: string;
}

/** A family that this version does not know has its id for a label. */
export function capabilityMeta(family: string): CapabilityMeta {
    return {
        family: family as CapabilityFamily,
        label: word("plugins:capability.label", family),
        risk: capabilityRisk(family),
        summary: word("plugins:capability.summary", family, t("plugins:capability.unknown")),
    };
}

export interface CapabilityCollection extends CollectionData {
    label: string;
    summary: string;
}

export const CAPABILITY_COLLECTIONS: CapabilityCollection[] = COLLECTIONS.map((c) => ({
    ...c,
    get label() {
        return t(`plugins:collection.label.${c.id}`);
    },
    get summary() {
        return t(`plugins:collection.summary.${c.id}`);
    },
}));

export function collectionByID(id: string): CapabilityCollection | undefined {
    return CAPABILITY_COLLECTIONS.find((c) => c.id === id);
}

// matchingCollection returns the highest-coverage collection that's
// fully satisfied by `granted` AND whose families are all declared
// (we can't claim "process" if the plugin doesn't even declare exec).
// Returns null when no collection matches — i.e. the operator's set
// is a custom mix.
//
// "Highest-coverage" = the longest families[] of the matching ones,
// so picking { fs.read, fs.write } highlights "file-management"
// rather than "read-only".
export function matchingCollection(
    declared: Set<string>,
    granted: Set<string>,
): CapabilityCollection | null {
    let best: CapabilityCollection | null = null;
    for (const c of CAPABILITY_COLLECTIONS) {
        // The collection's intent must be fully covered by `granted`,
        // restricted to the families this plugin actually declares.
        const expected = c.families.filter((f) => declared.has(f));
        if (expected.length === 0) continue;
        const allCovered = expected.every((f) => granted.has(f));
        if (!allCovered) continue;
        // No granted family outside the collection's authority.
        const noExtras = [...granted].every((f) => c.families.includes(f as CapabilityFamily) || !declared.has(f));
        if (!noExtras) continue;
        if (best === null || expected.length > best.families.filter((f) => declared.has(f)).length) {
            best = c;
        }
    }
    return best;
}
