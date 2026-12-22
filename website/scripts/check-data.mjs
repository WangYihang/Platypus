#!/usr/bin/env node
// Fails when the data behind the matrix and the directory does not add up, so
// that a new plugin or a new test result cannot be forgotten on the website.
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { docsMatrix } from "./docs-matrix.mjs";
import { EMBEDDED, REPO, systemPlugins, verify } from "./plugins.mjs";

const read = (f) => readFileSync(path.join(REPO, "website/data", f), "utf8");
const { targets } = load(read("platforms.yaml"));
const features = load(read("features.yaml")).groups.flatMap((g) => g.features);
const runs = existsSync(path.join(REPO, "website/data/results.json")) ? JSON.parse(read("results.json")).runs : {};
const plugins = systemPlugins();
const wrong = [];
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
// The list of the server is the truth about what it installs by itself.
const list = readFileSync(path.join(REPO, "internal/api/plugin_sync.go"), "utf8").match(/^var mandatorySystemPlugins = .*?^}/ms)[0].match(/^\t["\w.-]+,$/gm).length;
const automatic = plugins.filter((p) => !p.platforms.optional).length;
if (list !== automatic) wrong.push(`the server installs ${list} plugins by itself (mandatorySystemPlugins), the platforms.yaml files say ${automatic}: "optional: true" marks the others`);
if (!docsMatrix()) wrong.push('docs/plugins/CROSS_PLATFORM.md is out of date: run "pnpm docs:matrix" in website/');
if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
// No error, since the page says "not tested" there, but worth knowing.
for (const p of plugins.filter((x) => x.platforms.probe && !Object.values(runs).some((r) => r.results[x.id]))) console.log(`${p.id} has a probe and no recorded test: run "pnpm test:platforms"`);
console.log(`data: ${plugins.length} signed plugins, ${features.length} features, ${Object.keys(runs).length} test runs, all consistent`);
