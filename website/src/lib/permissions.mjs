// What a manifest asks for, with the risk of the web UI
// (desktop/frontend/src/lib/capabilityData.ts) and in the words of `texts`, which
// are the web UI's or their Chinese. A permission they do not know keeps its id.
import { capabilityRisk, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilityData.ts";
import english from "../../../desktop/frontend/src/i18n/locales/en-US/plugins.json" with { type: "json" };

export const RISK_LABELS = english.risk;

export const capabilityMeta = (family) => ({
    family, risk: capabilityRisk(family),
    label: english.capability.label[family] ?? family,
    summary: english.capability.summary[family] ?? english.capability.unknown,
});

export function permissions(manifest, texts = { risks: RISK_LABELS, permissions: {} }) {
    const caps = Object.entries(manifest.capabilities ?? {}).filter(([, v]) => v);
    return sortCapabilities(caps.map(([family, spec]) => ({ family, scope: Object.values(typeof spec === "object" ? spec : {}).flat() })))
        .map((c) => ({ ...c, ...capabilityMeta(c.family), ...texts.permissions[c.family], riskLabel: texts.risks[capabilityMeta(c.family).risk] }));
}

// A scope without a bound: any command, the whole disk, any address.
export const everything = (scope) => scope.find((s) => ["*", "/", "*:*"].includes(s));
