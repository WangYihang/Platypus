// What a manifest asks for, with the risk of the web UI
// (desktop/frontend/src/lib/capabilityData.ts) and in the words of the web UI, in
// English or Chinese. A permission it does not know keeps its id.
import { type CapabilityRisk, capabilityRisk, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilityData.ts";
import english from "../../../desktop/frontend/src/i18n/locales/en-US/plugins.json" with { type: "json" };
import chinese from "../../../desktop/frontend/src/i18n/locales/zh-CN/plugins.json" with { type: "json" };
import { type Manifest } from "./data.ts";
import { at } from "./util.ts";
import { type Lang, ZH } from "./i18n.ts";

// The two differ in the plurals of the texts that the site does not use.
const byLang: Record<Lang, Pick<typeof english, "risk" | "capability">> = { en: english, [ZH]: chinese };

export const risksIn = (lang: Lang): Record<CapabilityRisk, string> => byLang[lang].risk;

export interface Permission { family: string; scope: string[]; risk: CapabilityRisk; riskLabel: string; label: string; summary: string }

export function capabilityMeta(family: string, lang: Lang) {
    const { label, summary, unknown } = byLang[lang].capability;
    return { family, risk: capabilityRisk(family), label: at(label, family) ?? family, summary: at(summary, family) ?? unknown };
}

export function permissions(manifest: Pick<Manifest, "capabilities">, lang: Lang = "en"): Permission[] {
    const caps = Object.entries(manifest.capabilities ?? {}).flatMap(([family, spec]) => (spec ? [{ family, scope: spec === true ? [] : Object.values(spec).flat() }] : []));
    return sortCapabilities(caps).map((c) => ({ ...c, ...capabilityMeta(c.family, lang) })).map((c) => ({ ...c, riskLabel: risksIn(lang)[c.risk] }));
}

// A scope without a bound: any command, the whole disk, any address.
export const everything = (scope: string[]) => scope.find((s) => ["*", "/", "*:*"].includes(s));
