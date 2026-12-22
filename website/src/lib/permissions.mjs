// What a manifest asks for, in the words and with the risk of the web UI
// (desktop/frontend/src/lib/capabilities.ts).
import { RISK_LABELS, capabilityMeta, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilities.ts";

export function permissions(manifest) {
    const caps = Object.entries(manifest.capabilities ?? {}).filter(([, v]) => v);
    return sortCapabilities(caps.map(([family, spec]) => ({ family, scope: Object.values(typeof spec === "object" ? spec : {}).flat() })))
        .map((c) => ({ ...c, ...capabilityMeta(c.family), riskLabel: RISK_LABELS[capabilityMeta(c.family).risk] }));
}

// A scope without a bound: any command, the whole disk, any address.
export const everything = (scope) => scope.find((s) => ["*", "/", "*:*"].includes(s));
