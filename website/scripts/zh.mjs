#!/usr/bin/env node
// Fails when an English text changed and its Chinese one did not follow.
// zh.json remembers the English text each translation was made from:
//
//   node scripts/zh.mjs          checks
//   node scripts/zh.mjs --done   the Chinese is up to date with the English now
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { REPO } from "./plugins.mjs";

const RECORD = path.join(REPO, "website/src/i18n/zh.json");
const PAIRS = [
    ["website/src/i18n/landing.en.yaml", "website/src/i18n/landing.zh.yaml"],
    ["website/src/i18n/download.en.yaml", "website/src/i18n/download.zh.yaml"],
    ["website/src/i18n/sponsor.en.yaml", "website/src/i18n/sponsor.zh.yaml"],
    ["docs/quickstart.md", "docs/zh/quickstart.md"],
];
const read = (f) => readFileSync(path.join(REPO, f), "utf8");
// Lines that only break elsewhere, or comments in YAML, are no change.
const hash = (f) => createHash("sha256").update((f.endsWith(".yaml") ? JSON.stringify(load(read(f))) : read(f)).replace(/\s+/g, " ").trim()).digest("hex").slice(0, 16);
const keys = (v, at = "") => (typeof v === "object" ? Object.entries(v).flatMap(([k, x]) => keys(x, `${at}.${k}`)) : [at]).join("\n");
// What must be the same in both languages: the keys, or the commands.
const frame = (f) => (f.endsWith(".yaml") ? keys(load(read(f))) : [...read(f).matchAll(/^```[\s\S]*?^```/gm)].join("\n"));

const wrong = PAIRS.filter(([en, zh]) => frame(en) !== frame(zh)).map(([en, zh]) => `${zh}: ${en.endsWith(".yaml") ? "not the same keys" : "not the same commands"} as ${en}`);
if (process.argv.includes("--done") && !wrong.length) writeFileSync(RECORD, JSON.stringify(Object.fromEntries(PAIRS.map(([en, zh]) => [zh, hash(en)])), null, 2) + "\n");
const record = JSON.parse(readFileSync(RECORD, "utf8"));
for (const [en, zh] of PAIRS) if (record[zh] !== hash(en)) wrong.push(`${en} changed after ${zh} was written. Change the Chinese too, then run "pnpm zh:done" in website/`);
if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
console.log(`zh: ${PAIRS.length} translations follow their English text`);
