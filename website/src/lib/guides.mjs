// The guides of docs/ that exist in Chinese, as docs/zh/<file>, and which of
// them are older than the English. The install page and the quickstart belong to
// the pages of the site: they must follow the English, a guide may stay behind.
import { createHash } from "node:crypto";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";

const REPO = path.resolve(process.cwd(), "..");
const ZH_DOCS = path.join(REPO, "docs/zh");
/** Remembers the English text each translation was made from (scripts/zh.mjs). */
export const RECORD = path.join(REPO, "website/src/i18n/zh.json");
export const readRecord = () => JSON.parse(readFileSync(RECORD, "utf8"));

export const { versions, sidebar } = load(readFileSync(path.join(REPO, "website/data/docs.yaml"), "utf8"));
export const published = new Set(sidebar.flatMap((s) => s.pages));
export const slugOf = (file) => file.replace(/\.md$/, "").toLowerCase().replaceAll("_", "-");

// Lines that only break elsewhere are no change.
export const hash = (text) => createHash("sha256").update(text.replace(/\s+/g, " ").trim()).digest("hex").slice(0, 16);
const english = (file) => path.join(REPO, "docs", file);

/** The files in docs/zh, by their path below it. */
export const translated = readdirSync(ZH_DOCS, { recursive: true }).map((f) => f.split(path.sep).join("/")).filter((f) => f.endsWith(".md")).sort();
export const guides = translated.filter((f) => !["install.md", "quickstart.md"].includes(f));

/** The day of the English version a guide was translated from, if there is a newer one. */
export function outdatedSince(file) {
    const made = readRecord()[`docs/zh/${file}`];
    return made?.date && existsSync(english(file)) && made.hash !== hash(readFileSync(english(file), "utf8")) ? made.date : undefined;
}
