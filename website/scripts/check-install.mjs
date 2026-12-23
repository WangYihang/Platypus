#!/usr/bin/env node
// Fails when docs/install.md, the quick Compose file and the files they stand
// for no longer agree, or when the built quick start shows other commands. What the commands do is tested by hand, see
// docs/design/website.md.
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { isDeepStrictEqual } from "node:util";
import { load } from "js-yaml";
import { REPO } from "./plugins.mjs";
import { RELEASE } from "../site.config.mjs";

const read = (f) => readFileSync(path.join(REPO, f), "utf8");
const wrong = [];
const page = read("docs/install.md");
const [QUICK, FULL] = ["deploy/compose/quick/compose.yaml", "deploy/compose/docker-compose.yml"];

// One version everywhere. rc.2 is named as the one to come.
const full = load(read(FULL)).services["platypus-server"], quick = load(read(QUICK)).services["platypus-server"];
const image = full.image.replace(/\$\{\w+:-([^}]*)\}/g, "$1");
const versions = {
    [`${FULL} (image)`]: image.split(":")[1],
    [`${QUICK} (image)`]: quick.image.split(":")[1],
    "deploy/helm/platypus/Chart.yaml (appVersion)": load(read("deploy/helm/platypus/Chart.yaml")).appVersion,
};
for (const code of page.matchAll(/^```bash\n([\s\S]*?)^```/gm)) for (const [v] of code[1].matchAll(/\bv\d+\.\d+\.\d+[\w.-]*/g)) versions[`docs/install.md: ${v}`] = v;
for (const [where, v] of Object.entries(versions)) if (v !== RELEASE) wrong.push(`${where} is ${v}, website/site.config.mjs says ${RELEASE}`);
for (const f of ["docs/install.md", "docs/zh/install.md"]) if (!read(f).split("\n## ")[0].includes(RELEASE.slice(1))) wrong.push(`${f}: the note above the ways does not name ${RELEASE.slice(1)}`);

// The quick file is the full one with fewer choices.
if (quick.image !== image) wrong.push(`${QUICK}: image is ${quick.image}, ${FULL} has ${image}`);
for (const key of ["restart", "user", "read_only", "tmpfs", "cap_drop", "security_opt", "stop_grace_period", "healthcheck", "logging"])
    if (!isDeepStrictEqual(quick[key], full[key])) wrong.push(`${QUICK}: ${key} differs from ${FULL}`);

// What the page names is there: files of the repository, image, volumes, settings.
for (const [, f] of page.matchAll(/Platypus\/main\/([\w./-]+)/g)) if (!existsSync(path.join(REPO, f))) wrong.push(`docs/install.md: ${f} does not exist`);
for (const [, f] of page.matchAll(/(?<=[\s])Platypus\/(deploy\/[\w./-]+)/g)) if (!existsSync(path.join(REPO, f))) wrong.push(`docs/install.md: ${f} does not exist`);
if (!page.includes(`  ${image}\n`)) wrong.push(`docs/install.md: docker run does not use ${image}`);
if (!page.includes(`--stop-timeout ${parseInt(full.stop_grace_period)} `)) wrong.push(`docs/install.md: --stop-timeout is not the stop_grace_period of ${FULL}`);
const options = read("internal/utils/config/config.go");
for (const [name] of `${page}${read(QUICK)}`.matchAll(/\bPLATYPUS_[A-Z_]+/g)) if (!options.includes(`env:"${name}"`)) wrong.push(`${name} is no setting of the server`);

// The quick start shows the same commands: the first ones of each way and the
// one for the secret, one by one when they start the single file.
const plain = (html) => html.replaceAll("&quot;", '"').replaceAll("&#39;", "'").replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&#38;", "&").replaceAll("&amp;", "&");
const ways = page.split(/^## /m).slice(1).flatMap((s) => {
    const [first, admin] = [s, s.split(/^\*\*/m)[1] ?? ""].map((x) => x.match(/^```bash\n([\s\S]*?)\n```/m)?.[1]);
    return first ? [{ title: s.split("\n")[0], commands: admin ? [first, admin] : first.split("\n") }] : [];
});
if (ways.map((w) => w.title).join() !== "One file,Docker,Docker Compose,Helm") wrong.push("docs/install.md: the ways changed, src/layouts/Quickstart.astro has to follow");
const wanted = [...ways.flatMap((w) => w.commands), ".\\platypus-server_windows_amd64.exe"]; // release.mjs knows whether that file exists
for (const name of ["quickstart", "zh/quickstart"]) {
    const file = path.join(REPO, "website/dist", name, "index.html");
    if (!existsSync(file)) { wrong.push(`/${name}/ is not built: run pnpm build first`); continue; }
    const shown = [...readFileSync(file, "utf8").matchAll(/ data-copy="([^"]*)"/g)].map((m) => plain(m[1]));
    for (const c of wanted) if (!shown.includes(c)) wrong.push(`/${name}/ does not show this command of docs/install.md: ${c}`);
    for (const c of shown) if (!wanted.includes(c)) wrong.push(`/${name}/ shows a command that is not in docs/install.md: ${c}`);
}

if (wrong.length) { console.error([...new Set(wrong)].join("\n")); process.exit(1); }
console.log(`install: page, quick start, Compose files and chart agree on ${RELEASE}`);
