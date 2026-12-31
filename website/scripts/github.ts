// Questions to GitHub while the site is built. Without GITHUB_TOKEN they are
// anonymous, and GitHub often refuses those from Cloudflare's shared machines.
import { renameSync, writeFileSync } from "node:fs";
import path from "node:path";
import type { z } from "astro/zod";
import { REPOSITORY } from "../site.config.ts";
import { REPO, readJson } from "../src/lib/data.ts";
import { reason } from "../src/lib/util.ts";

const API = REPOSITORY.replace("https://github.com/", "https://api.github.com/repos/");
const LIMIT = 10_000;

/** What `get` gives, or an error after ten seconds. */
export async function inTime<T>(who: string, get: (signal: AbortSignal) => Promise<T>): Promise<T> {
    // The signal does not end the wait for a proxy that stays silent.
    let timer: NodeJS.Timeout | undefined;
    const late = new Promise<never>((_, no) => { timer = setTimeout(() => no(new Error(`${who} did not answer in time`)), LIMIT + 500); });
    return Promise.race([get(AbortSignal.timeout(LIMIT)), late]).finally(() => clearTimeout(timer));
}

/** The token goes to GitHub's API only. One with other characters is left out: the error of fetch would print it. */
export function headersFor(url: string, token = process.env.GITHUB_TOKEN ?? ""): Record<string, string> {
    const accept = "application/vnd.github+json", known = /^\w+$/.test(token.trim()) && new URL(url).origin === "https://api.github.com";
    return known ? { accept, authorization: `Bearer ${token.trim()}` } : { accept };
}

/** GitHub's answer about the repository, or an error after ten seconds. */
export const github = (what: string) => inTime("GitHub", async (signal): Promise<unknown> => {
    const answer = await fetch(API + what, { headers: headersFor(API + what), signal });
    if (!answer.ok) throw new Error(`GitHub answered ${answer.status}`);
    return answer.json();
});

/** At once, so that tests that run beside a build never read half a file. */
export function writeJson(file: string, value: unknown) {
    const to = path.join(REPO, file), whole = `${to}.${process.pid}`;
    writeFileSync(whole, JSON.stringify(value, null, 2) + "\n");
    renameSync(whole, to);
}

/** Writes what `ask` gives to website/.<name>.json, or else the copy that was saved in data/. */
export async function orSaved<T>(name: string, schema: z.ZodType<T, T>, ask: () => Promise<T>, version: (answer: T) => string) {
    let answer: T, from = "GitHub";
    try { answer = await ask(); } catch (e) { answer = readJson(schema, `website/data/${name}.json`); from = `the saved copy (${reason(e)})`; }
    writeJson(`website/.${name}.json`, answer);
    console.log(`${name}: ${version(answer)} from ${from}`);
}
