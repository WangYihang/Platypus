#!/usr/bin/env node
// Fails when the data behind the matrix and the directory does not add up, so
// that a new plugin or a new test result cannot be forgotten on the website.
import { existsSync, readdirSync } from "node:fs";
import path from "node:path";
import { docsMatrix } from "./docs-matrix.ts";
import { localTags, since } from "./since.ts";
import { RELEASE } from "../site.config.ts";
import { built } from "../src/lib/compatibility.ts";
import { type Limit, REPO, read, readFeatures, readPlatforms, readResults, readSince, readSummaries } from "../src/lib/data.ts";
import { docsPath } from "../../desktop/frontend/src/lib/docsLinks.ts";
import { corrections, has, versions as releases, wrongCorrections } from "../src/lib/guides.ts";
import { at, listOf, must, reason } from "../src/lib/util.ts";
import { EMBEDDED, short, systemPlugins, verify } from "./plugins.ts";

const { targets } = readPlatforms();
const features = readFeatures().flatMap((g) => g.features);
const { runs, agents, programs, versions } = readResults();
const plugins = systemPlugins();
const wrong: string[] = [], stale = new Set<string>();
const places = new Set<string>(targets.flatMap((t) => [t.id, t.os]));
const checkLimits = (who: string, limits: Limit[] = []) => {
    for (const l of limits) {
        if (!l.text) wrong.push(`${who}: a limit without a text`);
        for (const on of l.on) if (!places.has(on)) wrong.push(`${who}: a limit names "${on}", which is no platform`);
    }
};

for (const f of features) checkLimits(f.id, f.limits);
for (const p of plugins) {
    const name = short(p.id);
    try { verify(p, path.join(EMBEDDED, "publisher.pub")); } catch (e) { wrong.push(reason(e)); }
    if (!p.platforms.feature) { wrong.push(`${name}: add plugins/system/${name}/platforms.yaml (docs/design/website.md has the format)`); continue; }
    for (const id of listOf(p.platforms.feature)) if (!features.some((f) => f.id === id)) wrong.push(`${name}: "${id}" is not a row of features.yaml`);
    checkLimits(name, p.platforms.limits);
}
for (const [id, run] of Object.entries(runs)) {
    const target = targets.find((t) => t.id === id);
    if (!target) { wrong.push(`results.json: "${id}" is no platform`); continue; }
    for (const [key, r] of Object.entries(run.results)) {
        const p = plugins.find((x) => x.id === key);
        const what = p?.platforms ?? features.find((f) => f.check === key);
        if (!what) { wrong.push(`results.json: ${id} tested "${key}", which does not exist`); continue; }
        if (p && r.version !== p.version) wrong.push(`${key}: tested on ${id} with ${r.version}, the server ships ${p.version}: run "pnpm test:platforms ${id}"`);
        const limits = what.limits ?? [];
        if (r.result === "fail" && !limits.some((l) => l.on.includes(id) || l.on.includes(target.os))) wrong.push(`${key}: the test on ${id} failed, say why in its limits`);
    }
}
// The tables of processors and versions show what these runs recorded.
const shown = [...Object.entries(agents).map(([id, run]) => ({ id: `agent/${id}`, run })), ...Object.entries(programs).map(([id, run]) => ({ id, run }))];
for (const { id, run } of shown) {
    const [what = "", ...target] = id.split("/");
    if (!at(built, what)?.includes(target.join("/"))) wrong.push(`results.json: "${id}" is nothing a release builds`);
    if (run.emulated === undefined) wrong.push(`results.json: ${id} does not say whether it was emulated`);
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
const go = (dir: string) => readdirSync(path.join(REPO, dir)).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go")).map((f) => read(path.join(dir, f))).join("\n");
const code = ["internal/api", "internal/inventory", "internal/operations"].map(go).join("\n");
const constants = new Map([...code.matchAll(/^(?:const |\t)(\w+PluginID)\s*= (?:\w+\.)?("?[\w.-]+"?)/gm)].flatMap(([, name, value]) => (name && value && name !== value ? [[name, value]] : [])));
const resolve = (v: string | undefined): string | undefined => (v?.startsWith('"') ? v.slice(1, -1) : v && resolve(constants.get(v)));
const list = must(code.match(/^var MandatorySystemPlugins = .*?^}/ms)?.[0].match(/^\t["\w.-]+,$/gm), "the list MandatorySystemPlugins").map((l) => l.trim().slice(0, -1).replace("inventory.", ""));
const automatic = new Set<string>();
for (const entry of list) {
    const id = resolve(entry);
    if (!id) { wrong.push(`MandatorySystemPlugins: no plugin ID found for ${entry}`); continue; }
    automatic.add(id);
    const p = plugins.find((x) => x.id === id);
    const name = short(id);
    if (p?.platforms.optional) wrong.push(`${name}: the server installs it by itself (MandatorySystemPlugins), its platforms.yaml says "optional: true"`);
    if (p) continue;
    // Bundles are signed by hand, after the source is merged.
    if (existsSync(path.join(REPO, "plugins/system", name, "plugin.yaml"))) console.log(`note: ${name} is not signed yet, so the server does not have it`);
    else wrong.push(`${name}: in MandatorySystemPlugins, but there is no such plugin`);
}
for (const p of plugins) if (!p.platforms.optional && !automatic.has(p.id)) wrong.push(`${short(p.id)}: not in MandatorySystemPlugins, so its platforms.yaml needs "optional: true"`);
// Every release of version 2 has a summary, in both languages.
const headings = [...read("CHANGELOG.md").matchAll(/^## (\S+)/gm)].flatMap((m) => m[1] ?? []);
const summaries = readSummaries();
for (const h of headings.filter((x) => x.startsWith("v2."))) for (const lang of ["en", "zh"] as const) if (!summaries.find((s) => s.heading === h)?.[lang]?.new?.length) wrong.push(`${h}: no summary (${lang}) in data/changelog.yaml`);
for (const s of summaries) if (!headings.includes(s.heading)) wrong.push(`data/changelog.yaml: CHANGELOG.md has no version ${s.heading}`);

wrong.push(...wrongCorrections(corrections, has));

// The web UI of a release links to its docs, so the site has to have them. That
// of v2.0 links to GitHub.
const docs = releases.find((v) => v.tag === RELEASE);
if (!docs || (!RELEASE.startsWith("v2.0.") && docs.path !== docsPath(RELEASE))) wrong.push(`data/docs.yaml: "versions" needs ${RELEASE} at ${docsPath(RELEASE)}: scripts/set-release.sh writes it`);

// since.json follows the tags. A clone without them can only look at the release.
const known = readSince(), tags = localTags();
const newer = tags.some((t) => !known.releases.some((r) => r.tag === t)), all = known.releases.every((r) => tags.includes(r.tag));
if (!known.releases.some((r) => r.tag === RELEASE) || newer || (all && JSON.stringify(since(tags)) !== JSON.stringify(known))) wrong.push('data/since.json is out of date: run "pnpm since" in website/, with the git tags');
if (!docsMatrix()) wrong.push('docs/plugins/CROSS_PLATFORM.md is out of date: run "pnpm docs:matrix" in website/');
if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
// No error, since the page says "not tested" there, but worth knowing.
for (const p of plugins.filter((x) => x.platforms.probe && !Object.values(runs).some((r) => r.results[x.id]))) console.log(`${p.id} has a probe and no recorded test: run "pnpm test:platforms"`);
console.log(`data: ${plugins.length} signed plugins, ${features.length} features, ${Object.keys(runs).length + shown.length + versions.length} test runs, all consistent`);
