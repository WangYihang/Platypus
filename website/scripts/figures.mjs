#!/usr/bin/env node
// The figures of the project on GitHub, for the first page. The build asks
// GitHub and writes the answer to .figures.json; when GitHub does not answer
// in time or refuses, it takes data/figures.json, the last answer that was saved.
//
//   node scripts/figures.mjs --save    writes data/figures.json, and compares
//                                      data/comments.yaml with the originals
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { load } from "js-yaml";
import { github, orSaved } from "./github.mjs";

const WEB = fileURLToPath(new URL("..", import.meta.url));
const SAVED = path.join(WEB, "data/figures.json");

/** The figures in GitHub's three answers, or an error. */
export function figures(repo, people, releases, day) {
    if (![people, releases].every(Array.isArray)) throw new Error("not a list in the answer");
    // A full page may have another one after it, which nobody asked for.
    if (people.length === 100 || releases.length === 100) throw new Error("more than one page in the answer");
    const published = releases.filter((r) => !r.draft);
    const downloads = (list) => list.flatMap((r) => r.assets).reduce((n, a) => n + a.download_count, 0);
    const f = {
        day,
        stars: repo.stargazers_count,
        forks: repo.forks_count,
        // GitHub lists the AI assistant as a user.
        contributors: people.filter((p) => p.type === "User" && p.login !== "claude").length,
        downloads: downloads(published),
        downloads2: downloads(published.filter((r) => /^v2\./.test(r.tag_name))),
        since: published.map((r) => r.published_at.slice(0, 4)).sort()[0],
    };
    for (const [k, v] of Object.entries(f)) if (typeof v === "number" ? !(v > 0) : !v) throw new Error(`no ${k} in the answer`);
    return f;
}

const ask = async () => figures(...(await Promise.all([github(""), github("/contributors?per_page=100"), github("/releases?per_page=100")])), new Date().toISOString().slice(0, 10));

/** Writes .figures.json for the build. Never fails because of GitHub. */
export const prepareFigures = () => orSaved("figures", ask, SAVED, path.join(WEB, ".figures.json"));

/** Whether every part of a quote, between its "…", is in the original, in order. */
export function quoted(text, original) {
    let at = 0;
    const flat = original.replace(/\s+/g, " ");
    return text.split("…").map((s) => s.trim()).filter(Boolean).every((part) => {
        const i = flat.indexOf(part, at);
        at = i + part.length;
        return i >= 0;
    });
}

if (process.argv[1] === fileURLToPath(import.meta.url) && process.argv.includes("--save")) {
    const wrong = [];
    for (const c of load(readFileSync(path.join(WEB, "data/comments.yaml"), "utf8"))) {
        const o = await github(`/issues/comments/${c.id}`);
        if (o.user.login !== c.by || !o.created_at.startsWith(c.year) || !o.html_url.includes(`/${c.in}#`) || !quoted(c.text, o.body)) wrong.push(`data/comments.yaml: ${c.id} is not what ${o.html_url} says`);
    }
    if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
    const f = await ask();
    writeFileSync(SAVED, JSON.stringify(f, null, 2) + "\n");
    console.log(`data/figures.json: ${JSON.stringify(f)}`);
    process.exit(0);
}
