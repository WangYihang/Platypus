// What a manifest asks for, with the risk of the web UI
// (desktop/frontend/src/lib/capabilityData.ts) and in the words of the web UI, in
// English or Chinese. A permission it does not know keeps its id.
import { capabilityRisk, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilityData.ts";
import english from "../../../desktop/frontend/src/i18n/locales/en-US/plugins.json" with { type: "json" };
import chinese from "../../../desktop/frontend/src/i18n/locales/zh-CN/plugins.json" with { type: "json" };
import { ZH } from "./i18n.mjs";

const wordsIn = (lang) => (lang === ZH ? chinese : english);

export const risksIn = (lang) => wordsIn(lang).risk;

export function capabilityMeta(family, lang) {
    const { label, summary, unknown } = wordsIn(lang).capability;
    return { family, risk: capabilityRisk(family), label: label[family] ?? family, summary: summary[family] ?? unknown };
}

export function permissions(manifest, lang) {
    const caps = Object.entries(manifest.capabilities ?? {}).filter(([, v]) => v);
    return sortCapabilities(caps.map(([family, spec]) => ({ family, scope: Object.values(typeof spec === "object" ? spec : {}).flat() })))
        .map((c) => ({ ...c, ...capabilityMeta(c.family, lang) }))
        .map((c) => ({ ...c, riskLabel: risksIn(lang)[c.risk] }));
}

// A scope without a bound: any command, the whole disk, any address.
export const everything = (scope) => scope.find((s) => ["*", "/", "*:*"].includes(s));
