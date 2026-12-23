#!/usr/bin/env node
// The totals of the usage statistics, for their page. The build asks the
// receiver (receiver/worker.ts) and writes the answer to .usage.json; when it
// does not answer, it takes data/usage.json, the last answer that was saved.
//
//   node scripts/usage.ts --save    writes data/usage.json
import { Usage, checked } from "../src/lib/data.ts";
import { inside } from "../src/lib/util.ts";
import { SITE } from "../site.config.ts";
import { inTime, orSaved, writeJson } from "./github.ts";

const WHO = "the receiver";

/** The answer of the receiver with the day it was asked, or an error. */
export const usage = (answer: unknown, day: string): Usage => checked(Usage, { day, weeks: inside(answer, "weeks") }, "the totals");

const ask = () => inTime(WHO, async (signal) => {
    const answer = await fetch(`${SITE}/api/usage`, { signal, redirect: "error" });
    if (!answer.ok) throw new Error(`${WHO} answered ${answer.status}`);
    return usage(await answer.json(), new Date().toISOString().slice(0, 10));
});

/** Writes .usage.json for the build. Never fails because of the receiver. */
export const prepareUsage = () => orSaved("usage", Usage, ask, (u) => u.day, WHO);

if (process.argv[1] === import.meta.filename && process.argv.includes("--save")) {
    const totals = await ask();
    writeJson("website/data/usage.json", totals);
    console.log(`data/usage.json: ${totals.weeks.length} weeks`);
    process.exit(0);
}
