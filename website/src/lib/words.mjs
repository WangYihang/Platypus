// The words of a page that exists in both languages: src/i18n/<page>.en.yaml
// and <page>.zh.yaml, with the names in braces filled in.
import { readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { ZH } from "./i18n.mjs";

/** Fills in names in braces, with a space between a Latin and a Chinese word. */
export const fill = (text, values) => text.replace(/\{(\w+)\}/g, (_, k) => values[k]).replace(/(\w)(?=[\u4e00-\u9fff])|([\u4e00-\u9fff])(?=\w)/g, "$& ");

export function words(page, lang, values = {}) {
    const fill = (v) =>
        typeof v === "string" ? v.replace(/\{(\w+)\}/g, (all, k) => values[k] ?? all)
        : Array.isArray(v) ? v.map(fill)
        : Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x)]));
    return fill(load(readFileSync(path.join(process.cwd(), `src/i18n/${page}.${lang === ZH ? "zh" : "en"}.yaml`), "utf8")));
}
