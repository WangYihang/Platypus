#!/usr/bin/env node
// The totals of the usage statistics, for their page. The build asks the
// receiver (receiver/worker.mjs) and writes the answer to .usage.json; when it
// does not answer, it takes data/usage.json, the last answer that was saved.
//
//   node scripts/usage.mjs --save    writes data/usage.json
import { writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { inTime, orSaved } from "./github.mjs";
import { SITE } from "../site.config.mjs";

const WEB = fileURLToPath(new URL("..", import.meta.url));
const SAVED = path.join(WEB, "data/usage.json");
const WHO = "the receiver";

/** The answer of the receiver with the day it was asked, or an error. */
export function usage(answer, day) {
    const number = (n) => Number.isInteger(n) && n >= 0;
    const good = (w) => /^\d{4}-\d\d-\d\d$/.test(w?.week) && w.servers > 0 && number(w.servers) && Object.values(w.fields).every((f) => Object.values(f).every(number));
    if (!Array.isArray(answer?.weeks) || !answer.weeks.every(good)) throw new Error("not the totals");
    return { day, weeks: answer.weeks };
}

const ask = () => inTime(WHO, async (signal) => {
    const answer = await fetch(`${SITE}/api/usage`, { signal, redirect: "error" });
    if (!answer.ok) throw new Error(`${WHO} answered ${answer.status}`);
    return usage(await answer.json(), new Date().toISOString().slice(0, 10));
});

/** Writes .usage.json for the build. Never fails because of the receiver. */
export const prepareUsage = () => orSaved("usage", ask, SAVED, path.join(WEB, ".usage.json"), WHO);

if (process.argv[1] === fileURLToPath(import.meta.url) && process.argv.includes("--save")) {
    const totals = await ask();
    writeFileSync(SAVED, JSON.stringify(totals, null, 2) + "\n");
    console.log(`data/usage.json: ${totals.weeks.length} weeks`);
    process.exit(0);
}
