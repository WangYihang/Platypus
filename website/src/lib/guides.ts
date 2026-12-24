// The guides of docs/ that exist in Chinese, as docs/zh/<file>, and which of
// them are older than the English. The install page and the quickstart belong to
// the pages of the site: they must follow the English, a guide may stay behind.
import { createHash } from "node:crypto";
import { existsSync, readdirSync } from "node:fs";
import path from "node:path";
import { REPO, read, readDocs, readRecord } from "./data.ts";
import { must } from "./util.ts";

export const { versions, sidebar, related } = readDocs();
/** The version of the docs that follows the main branch, which has no tag. */
export const main = must(versions.find((v) => !v.tag), "data/docs.yaml: a version without a tag");
export const published = new Set(sidebar.flatMap((s) => s.pages));
export const slugOf = (file: string) => file.replace(/\.md$/, "").toLowerCase().replaceAll("_", "-");

// Lines that only break elsewhere are no change.
export const hash = (text: string) => createHash("sha256").update(text.replace(/\s+/g, " ").trim()).digest("hex").slice(0, 16);

/** The files in docs/zh, by their path below it. */
export const translated = readdirSync(path.join(REPO, "docs/zh"), { recursive: true, encoding: "utf8" }).map((f) => f.split(path.sep).join("/")).filter((f) => f.endsWith(".md")).sort();
export const guides = translated.filter((f) => !["install.md", "quickstart.md"].includes(f));

/** The day of the English version a guide was translated from, if there is a newer one. */
export function outdatedSince(file: string): string | undefined {
    const made = readRecord()[`docs/zh/${file}`], english = `docs/${file}`;
    return typeof made === "object" && existsSync(path.join(REPO, english)) && made.hash !== hash(read(english)) ? made.date : undefined;
}
