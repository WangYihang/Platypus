#!/usr/bin/env node
// Fails when an English text changed and its Chinese one did not follow. Guides
// in docs/zh may stay behind: they are only listed, and their page says so.
// zh.json remembers the English text each translation was made from:
//
//   node scripts/zh.mjs                          checks
//   node scripts/zh.mjs --done                   the pages of the site are up to date with the English now
//   node scripts/zh.mjs --done docs/zh/alerts.md  so is this guide
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { REPO } from "./plugins.mjs";
import { english as directory } from "../src/lib/directory.mjs";
import { RECORD, guides, hash, outdatedSince, published, readRecord } from "../src/lib/guides.mjs";

const read = (f) => readFileSync(path.join(REPO, f), "utf8");
const yaml = (f) => load(read(f));
const keys = (v, at = "") => (typeof v === "object" ? Object.entries(v).flatMap(([k, x]) => keys(x, `${at}.${k}`)) : [at]).join("\n");
const commands = (text) => [...text.matchAll(/^```[\s\S]*?^```/gm)].join("\n");

// Each has the name of the Chinese and of the English, and the text of both as
// data, so that comments in YAML are no change, or as Markdown.
const pair = (zh, en, zhText, enText) => ({ zh, en, zhText, enText });
const i18n = (page) => { const [en, zh] = ["en", "zh"].map((l) => `website/src/i18n/${page}.${l}.yaml`); return pair(zh, en, yaml(zh), yaml(en)); };
const doc = (file) => pair(`docs/zh/${file}`, `docs/${file}`, read(`docs/zh/${file}`), read(`docs/${file}`));
// Both languages in one file.
const LOG = "website/data/changelog.yaml", { versions } = yaml(LOG);
const log = (lang) => Object.fromEntries(versions.map((v) => [v.heading, v[lang] ?? {}]));
// The English of the plugin directory is in several places, one text for each
// plugin, so each is compared by itself.
const DIRECTORY = "website/src/i18n/directory.zh.yaml", chinese = yaml(DIRECTORY);
const parts = Object.entries(directory).flatMap(([kind, texts]) =>
    typeof Object.values(texts)[0] === "string"
        ? [pair(`${DIRECTORY}#${kind}`, `the English of "${kind}"`, chinese[kind] ?? {}, texts)]
        : [...new Set([...Object.keys(texts), ...Object.keys(chinese[kind] ?? {})])].map((id) => pair(`${DIRECTORY}#${kind}/${id}`, `the English of ${kind}/${id}`, chinese[kind]?.[id] ?? {}, texts[id] ?? {})));

const site = [...["landing", "features", "download", "quickstart", "try", "sponsor", "usage", "plugins", "pages", "compatibility"].map(i18n), doc("install.md"), doc("quickstart.md"), pair(`${LOG}#zh`, `${LOG}#en`, log("zh"), log("en")), ...parts];
const hashOf = ({ enText }) => hash(typeof enText === "string" ? enText : JSON.stringify(enText));
const differ = ({ zh, en, zhText, enText }) =>
    typeof enText === "string" ? commands(zhText) !== commands(enText) && `${zh}: not the same commands as ${en}`
    : keys(zhText) !== keys(enText) && `${zh}: not the same keys as ${en}`;

const record = readRecord();
const wrong = site.map(differ).filter(Boolean);
const args = process.argv.slice(2), done = args.includes("--done"), named = args.filter((a) => a !== "--done").map((a) => a.replace(/^.*(?=docs\/zh\/)/, ""));
const gone = guides.filter((f) => !existsSync(path.join(REPO, "docs", f)));
const living = guides.filter((f) => !gone.includes(f));
for (const name of named) {
    const file = living.find((f) => name === `docs/zh/${f}`);
    if (!file) { console.error(`${name}: no such guide in docs/zh, or no English one in docs`); process.exit(1); }
    const g = doc(file), differs = differ(g);
    if (differs) wrong.push(differs);
    else if (done) record[g.zh] = { hash: hashOf(g), date: new Date().toISOString().slice(0, 10) };
}
if (done && !wrong.length) {
    if (!named.length) for (const p of site) record[p.zh] = hashOf(p);
    const known = [...site.map((p) => p.zh), ...guides.map((f) => `docs/zh/${f}`)];
    writeFileSync(RECORD, JSON.stringify(Object.fromEntries(known.filter((k) => record[k]).map((k) => [k, record[k]])), null, 2) + "\n");
}
for (const p of site) if (record[p.zh] !== hashOf(p)) wrong.push(`${p.en} changed after ${p.zh} was written. Change the Chinese too, then run "pnpm zh:done" in website/`);
for (const f of living) {
    if (!record[`docs/zh/${f}`]) wrong.push(`docs/zh/${f} is new: run "pnpm zh:done docs/zh/${f}" in website/`);
    if (!published.has(f)) wrong.push(`docs/zh/${f}: docs/${f} is not in website/data/docs.yaml, so the website shows neither`);
}
if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
const old = living.filter(outdatedSince);
console.log(`zh: ${site.length} texts of the site follow their English, ${living.length - old.length} of ${guides.length} guides do`);
for (const f of old) console.log(`  docs/zh/${f} is older than docs/${f}: translated from the version of ${outdatedSince(f)}`);
for (const f of gone) console.log(`  docs/zh/${f}: docs/${f} is gone, delete the translation or move it with the English`);
