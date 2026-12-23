// Writes .texts.json, the words of the pages in both languages, for
// src/lib/words.ts: TypeScript knows the keys of a JSON file, but not those of
// YAML. astro.config.ts calls it, so it is there whenever Astro runs.
import { writeFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { WEB, read } from "../src/lib/data.ts";

export const PAGES = ["landing", "features", "download", "quickstart", "try", "sponsor", "usage", "plugins", "pages", "compatibility"];
export const fileOf = (page: string, lang: "en" | "zh") => `website/src/i18n/${page}.${lang}.yaml`;

export function writeTexts() {
    const all = (lang: "en" | "zh") => Object.fromEntries(PAGES.map((page) => [page, load(read(fileOf(page, lang)))]));
    writeFileSync(path.join(WEB, ".texts.json"), JSON.stringify({ en: all("en"), zh: all("zh") }));
}
