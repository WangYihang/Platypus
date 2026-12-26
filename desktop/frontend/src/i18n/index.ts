// The texts of the web UI, in English and Chinese. How to write them:
// docs/contributing/translations.md.

import dayjs from "dayjs";
import i18n from "i18next";
import { initReactI18next, useTranslation } from "react-i18next";

import common from "./locales/en-US/common.json";
import layout from "./locales/en-US/layout.json";
import { texts as editionTexts } from "@edition/plain";
import type { Namespace, TextGroup, TextKey } from "./keys";

export type { Namespace, TextGroup, TextKey };

// i18n-ignore: each language in its own words
export const LANGUAGES = { "en-US": "English", "zh-CN": "简体中文" } as const;
export type Language = keyof typeof LANGUAGES;
export const LANGUAGE_OPTIONS = Object.entries(LANGUAGES).map(([value, label]) => ({ value, label }));

// What the frame around every page says. Its English is part of the code: no
// request before the first page, and something to show if the other language
// cannot be loaded. A test compares the list with the imports of main.tsx.
const FRAME = { common, layout } satisfies Partial<Record<Namespace, object>>;
export const FRAME_TEXTS = Object.keys(FRAME) as Namespace[];

type Values = Record<string, string | number>;
/** The text of a key in the current language. In a component take it from
 *  useT, so that the component follows a change of the language. */
export type T = (key: TextKey, values?: Values) => string;

// Only what the user chose is kept; until then the browser decides, or in
// the desktop app the system.
const STORED = "platypus.lang";

const isLanguage = (tag: string | null): tag is Language => tag !== null && tag in LANGUAGES;

function chosen(): Language | undefined {
    try {
        const tag = localStorage.getItem(STORED);
        return isLanguage(tag) ? tag : undefined;
    } catch {
        return undefined;
    }
}

/** The first language of the list that there are texts in. */
export function preferred(tags: readonly string[]): Language {
    for (const tag of tags) {
        const same = (Object.keys(LANGUAGES) as Language[]).find((l) => l.slice(0, 2) === tag.slice(0, 2).toLowerCase());
        if (same) return same;
    }
    return "en-US";
}

void i18n.use(initReactI18next).init({
    lng: "en-US",
    fallbackLng: "en-US",
    resources: { "en-US": FRAME },
    interpolation: { escapeValue: false },
    // What English puts between two sentences is nothing in Chinese.
    returnEmptyString: true,
});

export const t: T = (key, values) => i18n.t(key, { ...values });

export function useT(): T {
    return useTranslation().t as unknown as T;
}

export const language = () => i18n.language as Language;

export function useLanguage(): Language {
    return useTranslation().i18n.language as Language;
}

/** The locale for Intl and toLocaleString. In English that is the one given,
 *  or else the browser's own. */
export const locale = (english?: string) => (language() === "en-US" ? english : language());

/** The words for a value the server or a plugin sent, by the value; the
 *  fallback, or the value itself, if there are none. */
export function word(group: TextGroup, value: string, fallback = value): string {
    const found = entry(group, value);
    return typeof found === "string" ? found : fallback;
}

function entry(group: string, id: string): unknown {
    const [ns = "", path = ""] = group.split(":");
    const entries: unknown = i18n.getResource(language(), ns, path);
    return entries && Object.hasOwn(entries, id) ? (entries as Record<string, unknown>)[id] : undefined;
}

/** The texts of a finding, a check or a note on findings by its id, which may
 *  have dots; none in English. For lib/findingText. */
export const findingTexts = (group: `findings:${"finding" | "check" | "note" | "sentence" | "warning"}`, id: string) =>
    entry(group, id) as Record<string, string> | undefined;

/** The texts of all findings by their ids; none in English. */
export const allFindingTexts = () =>
    (i18n.getResource(language(), "findings", "finding") ?? {}) as Record<string, { title?: string }>;

/** A text the server or a plugin sent, in the user's language by its id. In
 *  English it is always the one that was sent. */
export const translated = (group: TextGroup, id: string, sent: string) =>
    language() === "en-US" ? sent : word(group, id, sent);

const DETAILS = "details";

/** The forms of details of problems by group, each in English and Chinese;
 *  none in English. For lib/detailText. */
export const detailForms = () => i18n.getResourceBundle(language(), DETAILS) as Record<string, [string, string][]> | undefined;

const files = import.meta.glob<object>("./locales/*/*.json", { import: "default" });

// Those of an edition are few, and may be anywhere in the frame.
const used = new Set<Namespace>([...FRAME_TEXTS, ...Object.keys(editionTexts).map((file) => file.split("/")[1] as Namespace)]);
// The language that is loaded, before it is there.
let next: Language = "en-US";

async function load(lang: Language, namespaces: Iterable<Namespace>) {
    await Promise.all(
        // Every page may show an error that has a form.
        [...namespaces].flatMap((ns) => (ns === "common" ? [ns, DETAILS] : ns)).map(async (ns) => {
            const file = files[`./locales/${lang}/${ns}.json`];
            const own = editionTexts[`${lang}/${ns}`];
            // Findings and details have no file in English.
            if ((!file && !own) || i18n.hasResourceBundle(lang, ns)) return;
            const [texts, more] = await Promise.all([file?.(), own?.()]);
            i18n.addResourceBundle(lang, ns, { ...texts, ...more });
        }),
    );
}

/** Loads texts in the current language, and with every other one later. */
export async function loadTexts(...namespaces: Namespace[]) {
    for (const ns of namespaces) used.add(ns);
    await load(next, namespaces);
}

/** Adds the texts a part of the page needs to the loading of its code. */
export const withTexts =
    <M>(code: () => Promise<M>, ...namespaces: Namespace[]) =>
    async (): Promise<M> => {
        const [module] = await Promise.all([code(), loadTexts(...namespaces)]);
        return module;
    };

async function show(lang: Language) {
    const before = next;
    next = lang;
    try {
        await Promise.all([load(lang, used), lang === "zh-CN" && import("dayjs/locale/zh-cn")]);
    } catch (e) {
        next = before;
        throw e;
    }
    // Another choice may have come in between.
    if (next !== lang) return;
    dayjs.locale(lang === "zh-CN" ? "zh-cn" : "en");
    document.documentElement.lang = lang === "en-US" ? "en" : lang;
    await i18n.changeLanguage(lang);
}

/** Shows the language the user chose, or else the browser's. In English if
 *  its texts cannot be loaded. */
export const startLanguage = () => show(chosen() ?? preferred(navigator.languages)).catch(() => undefined);

/** Changes the language and remembers it. */
export async function setLanguage(lang: Language) {
    await show(lang);
    try {
        localStorage.setItem(STORED, lang);
    } catch {
        // Private mode: until the page is closed.
    }
}
