// What a manifest asks for, with the risk of the web UI
// (desktop/frontend/src/lib/capabilityData.ts) and in the words of the web UI, in
// English or Chinese. A permission it does not know keeps its id.
import { type CapabilityRisk, capabilityRisk, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilityData.ts";
import english from "../../../desktop/frontend/src/i18n/locales/en-US/plugins.json" with { type: "json" };
import chinese from "../../../desktop/frontend/src/i18n/locales/zh-CN/plugins.json" with { type: "json" };
import { type FixedCommand, type Manifest } from "./data.ts";
import { at } from "./util.ts";
import { type Lang, ZH } from "./i18n.ts";

// The two differ in the plurals of the texts that the site does not use.
const byLang: Record<Lang, Pick<typeof english, "risk" | "capability" | "name">> = { en: english, [ZH]: chinese };

export const risksIn = (lang: Lang): Record<CapabilityRisk, string> => byLang[lang].risk;

/** What the web UI calls the built-in plugins, in both languages, for the check of names. */
export const builtinNames = Object.values(byLang).flatMap((texts) => Object.entries(texts.name).map(([id, name]) => ({ id: `com.platypus.${id}`, manifest: { name } })));

export interface Permission { family: string; scope: string[]; risk: CapabilityRisk; riskLabel: string; label: string; summary: string }

export function capabilityMeta(family: string, lang: Lang) {
    const { label, summary, unknown } = byLang[lang].capability;
    return { family, risk: capabilityRisk(family), label: at(label, family) ?? family, summary: at(summary, family) ?? unknown };
}

const quote = (word: string) => (/^[A-Za-z0-9_@%+=:,./-]+$/.test(word) ? word : /'/.test(word) && !/["$`\\]/.test(word) ? `"${word}"` : `'${word.replaceAll("'", "'\\''")}'`);

/** The line the server and the agent show too: FixedCommand.Line in internal/pluginbundle. */
export function commandLine({ name, program, args = [], user, timeout_seconds }: FixedCommand) {
    const words = [...program.map((p, i) => (i ? `(or ${quote(p)})` : quote(p))), ...args.map(quote)];
    return `${name}, as ${user ? `user ${user}` : "the user of the agent"}, up to ${timeout_seconds} s: ${words.join(" ")}`;
}

const scopeOf = (spec: NonNullable<NonNullable<Manifest["capabilities"]>[string]>) =>
    typeof spec === "boolean" ? [] : Array.isArray(spec) ? spec.map(commandLine) : Object.values(spec).flat();

export function permissions(manifest: Pick<Manifest, "capabilities">, lang: Lang = "en"): Permission[] {
    const caps = Object.entries(manifest.capabilities ?? {}).flatMap(([family, spec]) => (spec ? [{ family, scope: scopeOf(spec) }] : []));
    return sortCapabilities(caps).map((c) => ({ ...c, ...capabilityMeta(c.family, lang) })).map((c) => ({ ...c, riskLabel: risksIn(lang)[c.risk] }));
}

// A scope without a bound: any command, the whole disk, any address.
export const everything = (scope: string[]) => scope.find((s) => ["*", "/", "*:*"].includes(s));
