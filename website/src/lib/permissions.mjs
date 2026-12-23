// What a manifest asks for, with the risk of the web UI
// (desktop/frontend/src/lib/capabilities.ts) and in the words of `texts`, which
// are the web UI's or their Chinese. A permission they do not know keeps its id.
import { RISK_LABELS, capabilityMeta, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilities.ts";

export function permissions(manifest, texts = { risks: RISK_LABELS, permissions: {} }) {
    const caps = Object.entries(manifest.capabilities ?? {}).filter(([, v]) => v);
    return sortCapabilities(caps.map(([family, spec]) => ({ family, scope: Object.values(typeof spec === "object" ? spec : {}).flat() })))
        .map((c) => ({ ...c, ...capabilityMeta(c.family), ...texts.permissions[c.family], riskLabel: texts.risks[capabilityMeta(c.family).risk] }));
}

// A scope without a bound: any command, the whole disk, any address.
export const everything = (scope) => scope.find((s) => ["*", "/", "*:*"].includes(s));
