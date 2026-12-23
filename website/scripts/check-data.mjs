#!/usr/bin/env node
// Fails when the data behind the matrix and the directory does not add up, so
// that a new plugin or a new test result cannot be forgotten on the website.
import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { docsMatrix } from "./docs-matrix.mjs";
import { FILE, localTags, since } from "./since.mjs";
import { RELEASE } from "../site.config.mjs";
import { built } from "../src/lib/compatibility.mjs";
import { EMBEDDED, REPO, systemPlugins, verify } from "./plugins.mjs";

const read = (f) => readFileSync(path.join(REPO, "website/data", f), "utf8");
const { targets } = load(read("platforms.yaml"));
const features = load(read("features.yaml")).groups.flatMap((g) => g.features);
const { runs = {}, agents = {}, programs = {}, versions = [] } = existsSync(path.join(REPO, "website/data/results.json")) ? JSON.parse(read("results.json")) : {};
const plugins = systemPlugins();
const wrong = [], stale = new Set();
const places = new Set(targets.flatMap((t) => [t.id, t.os]));
const checkLimits = (who, limits = []) => {
    for (const l of limits) {
        if (!l.text) wrong.push(`${who}: a limit without a text`);
        for (const on of l.on ?? []) if (!places.has(on)) wrong.push(`${who}: a limit names "${on}", which is no platform`);
    }
};

for (const f of features) checkLimits(f.id, f.limits);
for (const p of plugins) {
    const name = p.id.replace("com.platypus.", "");
    try { verify(p, path.join(EMBEDDED, "publisher.pub")); } catch (e) { wrong.push(e.message); }
    if (!p.platforms.feature) { wrong.push(`${name}: add examples/plugins/system/${name}/platforms.yaml (docs/design/website.md has the format)`); continue; }
    for (const id of [p.platforms.feature].flat()) if (!features.some((f) => f.id === id)) wrong.push(`${name}: "${id}" is not a row of features.yaml`);
    checkLimits(name, p.platforms.limits);
}
for (const [id, run] of Object.entries(runs)) {
    const target = targets.find((t) => t.id === id);
    if (!target) { wrong.push(`results.json: "${id}" is no platform`); continue; }
    for (const [key, r] of Object.entries(run.results)) {
        const p = plugins.find((x) => x.id === key);
        const what = p ?? features.find((f) => f.check === key);
        if (!what) { wrong.push(`results.json: ${id} tested "${key}", which does not exist`); continue; }
        if (p && r.version !== p.version) wrong.push(`${key}: tested on ${id} with ${r.version}, the server ships ${p.version}: run "pnpm test:platforms ${id}"`);
        const limits = (p ? p.platforms.limits : what.limits) ?? [];
        if (r.result === "fail" && !limits.some((l) => l.on.includes(id) || l.on.includes(target.os))) wrong.push(`${key}: the test on ${id} failed, say why in its limits`);
    }
}
// The tables of processors and versions show what these runs recorded.
const shown = Object.entries({ agent: agents, "": programs }).flatMap(([what, all]) => Object.entries(all).map(([id, run]) => [what ? `${what}/${id}` : id, run]));
for (const [id, run] of shown) {
    const [what, ...target] = id.split("/");
    if (!built[what]?.includes(target.join("/"))) wrong.push(`results.json: "${id}" is nothing a release builds`);
    if (!run.date || !run.environment || typeof run.emulated !== "boolean") wrong.push(`results.json: ${id} does not say when, where, or whether it was emulated`);
    for (const [key, r] of Object.entries(run.results)) {
        const p = plugins.find((x) => x.id === key);
        if (key.startsWith("com.platypus.") && !p) wrong.push(`results.json: ${id} tested "${key}", which does not exist`);
        if (p && r.version !== p.version) stale.add(id);
    }
}
if (stale.size) console.log(`note: plugins have a newer version than the one tested on ${[...stale].join(", ")}: run "pnpm test:platforms --arch"`);
if (!versions.some((v) => v.agent === RELEASE)) wrong.push(`results.json: no test of ${RELEASE} with the next version: run "pnpm test:platforms --versions ${RELEASE} <folder>"`);
// The list of the server is the truth about what it installs by itself. An
// entry is an ID or a constant for one.
const go = (dir) => readdirSync(path.join(REPO, dir)).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go")).map((f) => readFileSync(path.join(REPO, dir, f), "utf8")).join("\n");
const code = ["internal/api", "internal/inventory", "internal/operations"].map(go).join("\n");
const constants = Object.fromEntries([...code.matchAll(/^(?:const |\t)(\w+PluginID)\s*= (?:\w+\.)?("?[\w.-]+"?)/gm)].filter(([, name, value]) => name !== value).map(([, name, value]) => [name, value]));
const resolve = (v) => (v?.startsWith('"') ? v.slice(1, -1) : v && resolve(constants[v]));
const list = code.match(/^var mandatorySystemPlugins = .*?^}/ms)[0].match(/^\t["\w.-]+,$/gm).map((l) => l.trim().slice(0, -1));
const automatic = new Set();
for (const entry of list) {
    const id = resolve(entry);
    if (!id) { wrong.push(`mandatorySystemPlugins: no plugin ID found for ${entry}`); continue; }
    automatic.add(id);
    const p = plugins.find((x) => x.id === id);
    const name = id.replace("com.platypus.", "");
    if (p?.platforms.optional) wrong.push(`${name}: the server installs it by itself (mandatorySystemPlugins), its platforms.yaml says "optional: true"`);
    if (p) continue;
    // Bundles are signed by hand, after the source is merged.
    if (existsSync(path.join(REPO, "examples/plugins/system", name, "plugin.yaml"))) console.log(`note: ${name} is not signed yet, so the server does not have it`);
    else wrong.push(`${name}: in mandatorySystemPlugins, but there is no such plugin`);
}
for (const p of plugins) if (!p.platforms.optional && !automatic.has(p.id)) wrong.push(`${p.id.replace("com.platypus.", "")}: not in mandatorySystemPlugins, so its platforms.yaml needs "optional: true"`);
// Every release of version 2 has a summary, in both languages.
const headings = [...readFileSync(path.join(REPO, "CHANGELOG.md"), "utf8").matchAll(/^## (\S+)/gm)].map((m) => m[1]);
const summaries = load(read("changelog.yaml")).versions;
for (const h of headings.filter((x) => x.startsWith("v2."))) for (const lang of ["en", "zh"]) if (!summaries.find((s) => s.heading === h)?.[lang]?.new?.length) wrong.push(`${h}: no summary (${lang}) in data/changelog.yaml`);
for (const s of summaries) if (!headings.includes(s.heading)) wrong.push(`data/changelog.yaml: CHANGELOG.md has no version ${s.heading}`);

// since.json follows the tags. A clone without them can only look at the release.
const known = JSON.parse(readFileSync(FILE, "utf8")), tags = localTags();
const newer = tags.some((t) => !known.releases.some((r) => r.tag === t)), all = known.releases.every((r) => tags.includes(r.tag));
if (!known.releases.some((r) => r.tag === RELEASE) || newer || (all && JSON.stringify(since(tags)) !== JSON.stringify(known))) wrong.push('data/since.json is out of date: run "pnpm since" in website/, with the git tags');
if (!docsMatrix()) wrong.push('docs/plugins/CROSS_PLATFORM.md is out of date: run "pnpm docs:matrix" in website/');
if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
// No error, since the page says "not tested" there, but worth knowing.
for (const p of plugins.filter((x) => x.platforms.probe && !Object.values(runs).some((r) => r.results[x.id]))) console.log(`${p.id} has a probe and no recorded test: run "pnpm test:platforms"`);
console.log(`data: ${plugins.length} signed plugins, ${features.length} features, ${Object.keys(runs).length + shown.length + versions.length} test runs, all consistent`);
