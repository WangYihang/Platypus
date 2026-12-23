// Questions to GitHub while the site is built. Anonymous, so GitHub may refuse.
import { readFileSync, writeFileSync } from "node:fs";
import { REPOSITORY } from "../site.config.mjs";

const API = REPOSITORY.replace("https://github.com/", "https://api.github.com/repos/");
const LIMIT = 10_000;

/** GitHub's answer about the repository, or an error after ten seconds. */
export async function github(what) {
    const get = async () => {
        const answer = await fetch(API + what, { headers: { accept: "application/vnd.github+json" }, signal: AbortSignal.timeout(LIMIT) });
        if (!answer.ok) throw new Error(`GitHub answered ${answer.status}`);
        return answer.json();
    };
    // The signal does not end the wait for a proxy that stays silent.
    let timer;
    const late = new Promise((_, no) => { timer = setTimeout(() => no(new Error("GitHub did not answer in time")), LIMIT + 500); });
    return Promise.race([get(), late]).finally(() => clearTimeout(timer));
}

/** Writes what `ask` gives to `out`, or else the copy that was saved. */
export async function orSaved(name, ask, saved, out) {
    let answer, from = "GitHub";
    try { answer = await ask(); } catch (e) { answer = JSON.parse(readFileSync(saved, "utf8")); from = `the saved copy (${e.message})`; }
    writeFileSync(out, JSON.stringify(answer, null, 2) + "\n");
    console.log(`${name}: ${answer.tag ?? answer.day} from ${from}`);
}
