#!/usr/bin/env node
// The figures of the project on GitHub, for the first page; the number of
// contributors comes from people.ts, with their list. The build asks
// GitHub and writes the answer to .figures.json; when GitHub does not answer
// in time or refuses, it takes data/figures.json, the last answer that was saved.
//
//   node scripts/figures.ts --save    writes data/figures.json, and compares
//                                      data/comments.yaml with the originals
import { z } from "astro/zod";
import { Figures, checked, readComments } from "../src/lib/data.ts";
import { github, orSaved, writeJson } from "./github.ts";

const Repository = z.object({ stargazers_count: z.number().optional(), forks_count: z.number().optional() });
const Releases = z.array(z.object({ tag_name: z.string(), draft: z.boolean().optional(), published_at: z.string().nullable(), assets: z.array(z.object({ download_count: z.number() })) }));
const Comment = z.object({ user: z.object({ login: z.string(), id: z.number() }), created_at: z.string(), html_url: z.string(), body: z.string() });

/** The figures in GitHub's two answers, or an error. */
export function figures(repo: unknown, answer: unknown, day: string): Figures {
    const { stargazers_count: stars, forks_count: forks } = checked(Repository, repo, "the answer"), releases = checked(Releases, answer, "the answer");
    // A full page may have another one after it, which nobody asked for.
    if (releases.length === 100) throw new Error("more than one page in the answer");
    const published = releases.filter((r) => !r.draft);
    const downloads = (list: typeof releases) => list.flatMap((r) => r.assets).reduce((n, a) => n + a.download_count, 0);
    return checked(Figures, {
        day, stars, forks,
        downloads: downloads(published),
        downloads2: downloads(published.filter((r) => /^v2\./.test(r.tag_name))),
        since: published.flatMap((r) => r.published_at?.slice(0, 4) ?? []).sort()[0],
    }, "the figures in the answer");
}

const ask = async () => {
    const [repo, releases] = await Promise.all([github(""), github("/releases?per_page=100")]);
    return figures(repo, releases, new Date().toISOString().slice(0, 10));
};

/** Writes .figures.json for the build. Never fails because of GitHub. */
export const prepareFigures = () => orSaved("figures", Figures, ask, (f) => f.day);

/** Whether every part of a quote, between its "…", is in the original, in order. */
export function quoted(text: string, original: string) {
    let at = 0;
    const flat = original.replace(/\s+/g, " ");
    return text.split("…").map((s) => s.trim()).filter(Boolean).every((part) => {
        const i = flat.indexOf(part, at);
        at = i + part.length;
        return i >= 0;
    });
}

if (process.argv[1] === import.meta.filename && process.argv.includes("--save")) {
    const wrong: string[] = [];
    for (const c of readComments()) {
        const o = checked(Comment, await github(`/issues/comments/${c.id}`), `comment ${c.id}`);
        if (o.user.login !== c.by || o.user.id !== c.user || !o.created_at.startsWith(c.day) || !o.html_url.includes(`/${c.in}#`) || !quoted(c.text, o.body)) wrong.push(`data/comments.yaml: ${c.id} is not what ${o.html_url} says`);
    }
    if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
    const f = await ask();
    writeJson("website/data/figures.json", f);
    console.log(`data/figures.json: ${JSON.stringify(f)}`);
    process.exit(0);
}
