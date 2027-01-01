#!/usr/bin/env node
// Prints the totals of the last weeks for the owner of the Cloudflare account,
// as they are: also of weeks that are not published, and of this one.
//
//   pnpm usage            the last 4 weeks
//   pnpm usage 12         the last 12
//   pnpm usage --local    of the receiver that runs on this machine
import { execFileSync } from "node:child_process";
import { inside } from "../src/lib/util.ts";

interface Row { week: string; field: string; value: string; servers: number }

/** The rows as a text: a week, and below it each field with its values. */
export function report(rows: Row[]) {
    const out: string[] = [];
    let week = "", field = "";
    for (const r of rows.toSorted((a, b) => b.week.localeCompare(a.week) || Number(b.field === "servers") - Number(a.field === "servers") || a.field.localeCompare(b.field) || b.servers - a.servers)) {
        if (r.week !== week) out.push(`${week && "\n"}Week of ${r.week}`);
        if (r.week !== week || r.field !== field) out.push(`  ${r.field}`);
        ({ week, field } = r);
        out.push(`    ${String(r.servers).padStart(6)}  ${r.value || "all"}`);
    }
    return out.length ? out.join("\n") : "No messages in these weeks.";
}

if (process.argv[1] === import.meta.filename) {
    const args = process.argv.slice(2), weeks = Number(args.find((a) => /^\d+$/.test(a)) ?? 4);
    const sql = `SELECT week, field, value, servers FROM totals WHERE week > date('now', '-${weeks * 7} days')`;
    const printed = execFileSync("npx", ["wrangler", "d1", "execute", "DB", args.includes("--local") ? "--local" : "--remote", "--json", "--command", sql], { cwd: import.meta.dirname, encoding: "utf8", stdio: ["inherit", "pipe", "inherit"] });
    const [answer] = JSON.parse(printed) as unknown[];
    console.log(report(inside(answer, "results") as Row[]));
}
