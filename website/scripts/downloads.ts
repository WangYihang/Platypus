#!/usr/bin/env node
// The downloads of plugins, for their pages. The build asks the website that is
// online (downloads.ts) and writes the answer to .downloads.json; when it does not
// answer, or nobody counts, it takes data/downloads.json, the last saved answer.
//
//   node scripts/downloads.ts --save    writes data/downloads.json
import { PATH } from "../downloads.ts";
import { SITE } from "../site.config.ts";
import { Downloads, checked, readJson } from "../src/lib/data.ts";
import { reason } from "../src/lib/util.ts";
import { inTime, writeJson } from "./github.ts";

const WHO = "the website";

export const askDownloads = (site = SITE) => inTime(WHO, async (signal) => {
    const answer = await fetch(site + PATH, { signal, redirect: "error" });
    if (!answer.ok) throw new Error(`${WHO} answered ${answer.status}`);
    return checked(Downloads, await answer.json(), "the downloads");
});

/** The numbers for the build, and where they are from. Never fails because of the count. */
export async function chooseDownloads(ask = askDownloads): Promise<[Downloads, string]> {
    try { return [await ask(), WHO]; } catch (e) { return [readJson(Downloads, "website/data/downloads.json"), `the saved copy (${reason(e)})`]; }
}

export async function prepareDownloads() {
    const [all, from] = await chooseDownloads();
    writeJson("website/.downloads.json", all);
    console.log(`downloads: ${Object.keys(all.plugins).length} plugins from ${from}`);
}

if (process.argv[1] === import.meta.filename && process.argv.includes("--save")) {
    writeJson("website/data/downloads.json", await askDownloads());
    process.exit(0);
}
