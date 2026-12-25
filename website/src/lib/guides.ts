// The guides of docs/ that exist in Chinese, as docs/zh/<file>, and which of
// them are older than the English. The install page and the quickstart belong to
// the pages of the site: they must follow the English, a guide may stay behind.
import { createHash } from "node:crypto";
import { existsSync, readdirSync } from "node:fs";
import path from "node:path";
import { headingsOf } from "../../../desktop/frontend/src/lib/guideText.ts";
import { type Correction, RECORD, REPO, type Version, WEB, read, readDocs, readRecord } from "./data.ts";
import { must } from "./util.ts";

export const { versions, sidebar, related, corrections } = readDocs();
/** The version of the docs that follows the main branch, which has no tag. */
export const main = must(versions.find((v) => !v.tag), "data/docs.yaml: a version without a tag");
export const published = new Set(sidebar.flatMap((s) => s.pages));

/** The ids that GitHub and the website give the headings of a Markdown file. */
export const idsOf = (text: string) => headingsOf(text).map((h) => h.id);

/** What does not add up in "corrections": the release, its pages, and the section they lead to, of main or of the release "in". */
export function wrongCorrections(list: Correction[], has: (v: Version, file: string) => boolean): string[] {
    return list.flatMap(({ version, pages, link, in: target = main.id }) => {
        const v = versions.find((x) => x.id === version && x.tag), to = versions.find((x) => x.id === target), [file = "", id] = link.split("#");
        const say = (what: string) => `data/docs.yaml: corrections: ${what}`;
        if (!v) return [say(`"${version}" is no release in "versions"`)];
        if (!to) return [say(`"${target}" is no version in "versions"`)];
        const wrong = pages.filter((p) => !has(v, p)).map((p) => say(`${version} has no page ${p}`));
        const text = path.join(rootOf(to), "docs", file); // a release is only there after scripts/prepare.ts
        if (!has(to, file)) wrong.push(say(`${link}: ${to.id} has no such page`));
        else if (id !== undefined && existsSync(text) && !idsOf(read(text)).includes(id)) wrong.push(say(`${link}: the page has no such heading`));
        return wrong;
    });
}

// Lines that only break elsewhere are no change.
export const hash = (text: string) => createHash("sha256").update(text.replace(/\s+/g, " ").trim()).digest("hex").slice(0, 16);

/** Where the files of a version are: the tree, or what scripts/prepare.ts took from the tag. */
export const rootOf = (v: Version) => (v.tag ? path.join(WEB, ".versions", v.tag) : REPO);
export const has = (v: Version, file: string) => published.has(file) && existsSync(path.join(rootOf(v), "docs", file));

/** From the first version on whose API description has groups: older ones lack most that a page shows. */
export const hasReference = (v: Version) => {
    const file = path.join(rootOf(v), "docs/swagger.json");
    return existsSync(file) && "tags" in JSON.parse(read(file));
};
const REFERENCE = "api-reference";
export const referenceUrl = (v: Version, group?: string) => `/${v.path}/${REFERENCE}/${group ? `${group}/` : ""}`;

/** The files in docs/zh of a version, by their path below it. The first releases have none. */
export function translatedIn(v: Version): string[] {
    const dir = path.join(rootOf(v), "docs/zh");
    return existsSync(dir) ? readdirSync(dir, { recursive: true, encoding: "utf8" }).map((f) => f.split(path.sep).join("/")).filter((f) => f.endsWith(".md")).sort() : [];
}
export const translated = translatedIn(main);
export const guides = translated.filter((f) => !["install.md", "quickstart.md"].includes(f));

/** The day of the English version a guide was translated from, if there is a newer one. */
export function outdatedSince(file: string, v = main): string | undefined {
    const root = rootOf(v), english = path.join(root, "docs", file);
    const made = existsSync(path.join(root, RECORD)) ? readRecord(root)[`docs/zh/${file}`] : undefined;
    return typeof made === "object" && existsSync(english) && made.hash !== hash(read(english)) ? made.date : undefined;
}
