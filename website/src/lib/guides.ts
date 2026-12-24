// The guides of docs/ that exist in Chinese, as docs/zh/<file>, and which of
// them are older than the English. The install page and the quickstart belong to
// the pages of the site: they must follow the English, a guide may stay behind.
import { createHash } from "node:crypto";
import { existsSync, readdirSync } from "node:fs";
import path from "node:path";
import { type Correction, REPO, type Version, read, readDocs, readRecord } from "./data.ts";
import { must } from "./util.ts";

export const { versions, sidebar, related, corrections } = readDocs();
/** The version of the docs that follows the main branch, which has no tag. */
export const main = must(versions.find((v) => !v.tag), "data/docs.yaml: a version without a tag");
export const published = new Set(sidebar.flatMap((s) => s.pages));
export const slugOf = (file: string) => file.replace(/\.md$/, "").toLowerCase().replaceAll("_", "-");

/** The ids that GitHub and the website give the headings of a Markdown file. */
const idsOf = (text: string) => [...text.replace(/^```[\s\S]*?^```/gm, "").matchAll(/^#{1,6} (.+)$/gm)].map((m) => (m[1] ?? "").trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/g, "-"));

/** What does not add up in "corrections": the release, its pages, and the section of main they lead to. */
export function wrongCorrections(list: Correction[], has: (v: Version, file: string) => boolean): string[] {
    return list.flatMap(({ version, pages, link }) => {
        const v = versions.find((x) => x.id === version && x.tag), [file = "", id] = link.split("#");
        const say = (what: string) => `data/docs.yaml: corrections: ${what}`;
        if (!v) return [say(`"${version}" is no release in "versions"`)];
        const wrong = pages.filter((p) => !has(v, p)).map((p) => say(`${version} has no page ${p}`));
        if (!has(main, file)) wrong.push(say(`${link}: main has no such page`));
        else if (id !== undefined && !idsOf(read(`docs/${file}`)).includes(id)) wrong.push(say(`${link}: the page has no such heading`));
        return wrong;
    });
}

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
