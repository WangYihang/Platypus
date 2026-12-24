#!/usr/bin/env node
// Fails when an English text changed and its Chinese one did not follow. Guides
// in docs/zh may stay behind: they are only listed, and their page says so.
// zh.json remembers the English text each translation was made from:
//
//   node scripts/zh.ts                          checks
//   node scripts/zh.ts --done                   the pages of the site are up to date with the English now
//   node scripts/zh.ts --done docs/zh/alerts.md  so is this guide
import { existsSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { CHANGELOG, CHINESE_DIRECTORY, RECORD, REPO, read, readChineseDirectory, readRecord, readSummaries } from "../src/lib/data.ts";
import { english as directory } from "../src/lib/directory.ts";
import { guides, hash, outdatedSince, published } from "../src/lib/guides.ts";
import { at, keys, unique } from "../src/lib/util.ts";
import { writeJson } from "./github.ts";
import { PAGES, fileOf } from "./texts.ts";

const paths = (v: unknown, at = ""): string => (typeof v === "object" && v !== null ? Object.entries(v).map(([k, x]) => paths(x, `${at}.${k}`)) : [at]).join("\n");
const commands = (text: string) => [...text.matchAll(/^```[\s\S]*?^```/gm)].join("\n");

// Each has the name of the Chinese and of the English, and the text of both as
// data, so that comments in YAML are no change, or as Markdown.
interface Pair { zh: string; en: string; zhText: unknown; enText: unknown }
const pair = (zh: string, en: string, zhText: unknown, enText: unknown): Pair => ({ zh, en, zhText, enText });
const page = (name: string) => { const zh = fileOf(name, "zh"), en = fileOf(name, "en"); return pair(zh, en, load(read(zh)), load(read(en))); };
const doc = (file: string) => pair(`docs/zh/${file}`, `docs/${file}`, read(`docs/zh/${file}`), read(`docs/${file}`));
// Both languages in one file.
const log = (lang: "en" | "zh") => Object.fromEntries(readSummaries().map((v) => [v.heading, v[lang] ?? {}]));
// The English of the plugin directory is in several places, one text for each
// plugin, so each is compared by itself.
const chinese = readChineseDirectory();
const parts = keys(directory).flatMap((kind) => {
    const texts: Record<string, unknown> = directory[kind], own: Record<string, unknown> = chinese[kind];
    return typeof Object.values(texts)[0] === "string"
        ? [pair(`${CHINESE_DIRECTORY}#${kind}`, `the English of "${kind}"`, own, texts)]
        : unique([...Object.keys(texts), ...Object.keys(own)]).map((id) => pair(`${CHINESE_DIRECTORY}#${kind}/${id}`, `the English of ${kind}/${id}`, at(own, id) ?? {}, at(texts, id) ?? {}));
});

const site = [...PAGES.map(page), doc("install.md"), doc("quickstart.md"), pair(`${CHANGELOG}#zh`, `${CHANGELOG}#en`, log("zh"), log("en")), ...parts];
const hashOf = ({ enText }: Pair) => hash(typeof enText === "string" ? enText : JSON.stringify(enText));
const differ = ({ zh, en, zhText, enText }: Pair) =>
    typeof enText === "string" && typeof zhText === "string" ? (commands(zhText) === commands(enText) ? [] : [`${zh}: not the same commands as ${en}`])
    : paths(zhText) === paths(enText) ? [] : [`${zh}: not the same keys as ${en}`];

const record = readRecord();
const wrong = site.flatMap(differ);
const args = process.argv.slice(2), done = args.includes("--done"), named = args.filter((a) => a !== "--done").map((a) => a.replace(/^.*(?=docs\/zh\/)/, ""));
const gone = guides.filter((f) => !existsSync(path.join(REPO, "docs", f)));
const living = guides.filter((f) => !gone.includes(f));
for (const name of named) {
    const file = living.find((f) => name === `docs/zh/${f}`);
    if (!file) { console.error(`${name}: no such guide in docs/zh, or no English one in docs`); process.exit(1); }
    const g = doc(file), differs = differ(g);
    if (differs.length) wrong.push(...differs);
    else if (done) record[g.zh] = { hash: hashOf(g), date: new Date().toISOString().slice(0, 10) };
}
if (done && !wrong.length) {
    if (!named.length) for (const p of site) record[p.zh] = hashOf(p);
    const known = [...site.map((p) => p.zh), ...guides.map((f) => `docs/zh/${f}`)];
    writeJson(RECORD, Object.fromEntries(known.flatMap((k) => (record[k] ? [[k, record[k]]] : []))));
}
for (const p of site) if (record[p.zh] !== hashOf(p)) wrong.push(`${p.en} changed after ${p.zh} was written. Change the Chinese too, then run "pnpm zh:done" in website/`);
for (const f of living) {
    if (!record[`docs/zh/${f}`]) wrong.push(`docs/zh/${f} is new: run "pnpm zh:done docs/zh/${f}" in website/`);
    if (!published.has(f)) wrong.push(`docs/zh/${f}: docs/${f} is not in website/data/docs.yaml, so the website shows neither`);
}
if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
const old = living.filter((f) => outdatedSince(f));
console.log(`zh: ${site.length} texts of the site follow their English, ${living.length - old.length} of ${guides.length} guides do`);
for (const f of old) console.log(`  docs/zh/${f} is older than docs/${f}: translated from the version of ${outdatedSince(f)}`);
for (const f of gone) console.log(`  docs/zh/${f}: docs/${f} is gone, delete the translation or move it with the English`);
