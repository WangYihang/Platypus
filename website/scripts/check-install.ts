#!/usr/bin/env node
// Fails when docs/install.md, the quick Compose file and the files they stand
// for no longer agree, or when the built quick start shows other commands. What the commands do is tested by hand, see
// docs/design/website.md. The demo in containers has a smoke test,
// deploy/compose/demo/smoke-test.sh; here it must keep its protections.
import { existsSync } from "node:fs";
import path from "node:path";
import { isDeepStrictEqual } from "node:util";
import { z } from "astro/zod";
import { load, YAML11_SCHEMA } from "js-yaml";
import { RELEASE, SITE } from "../site.config.ts";
import { REPO, checked, read, readYaml } from "../src/lib/data.ts";
import { at, unique } from "../src/lib/util.ts";

const wrong: string[] = [];
const page = read("docs/install.md");
const QUICK = "deploy/compose/quick/compose.yaml", FULL = "deploy/compose/docker-compose.yml", DEMO = "deploy/compose/demo/compose.yaml";

// What has a type here is read by name; the rest of a service is only compared.
const Service = z.looseObject({ image: z.string() });
const Server = Service.extend({ stop_grace_period: z.string() });
const Compose = z.object({ services: z.object({ "platypus-server": Server }) });
const Container = Service.extend({
    volumes: z.array(z.unknown()).optional(), configs: z.array(z.object({ source: z.string() })).optional(), ports: z.array(z.unknown()).optional(),
    network_mode: z.string().optional(), networks: z.array(z.string()).optional(),
});
const Network = z.object({ internal: z.boolean().optional(), driver_opts: z.record(z.string(), z.unknown()) });
const Demo = z.object({
    services: z.object({ server: Container }).catchall(Container), volumes: z.record(z.string(), z.unknown()), configs: z.record(z.string(), z.object({})),
    networks: z.object({ hosts: Network, browser: Network }),
});
const demo = checked(Demo, load(read(DEMO), { schema: YAML11_SCHEMA }), DEMO); // which knows <<

// One version everywhere. rc.2 is named as the one to come.
const full = readYaml(Compose, FULL).services["platypus-server"], quick = readYaml(Compose, QUICK).services["platypus-server"];
const defaults = (s: string) => s.replace(/\$\{\w+:-([^}]*)\}/g, "$1");
const image = defaults(full.image), quickImage = defaults(quick.image);
const versions: Record<string, string | undefined> = {
    [`${FULL} (image)`]: image.split(":")[1],
    [`${QUICK} (image)`]: quickImage.split(":")[1],
    [`${DEMO} (image)`]: demo.services.server.image.split(":")[1],
    "deploy/helm/platypus/Chart.yaml (appVersion)": readYaml(z.object({ appVersion: z.string() }), "deploy/helm/platypus/Chart.yaml").appVersion,
};
// Every version in the commands, that of the chart has no "v" before it.
for (const f of ["docs/install.md", "docs/zh/install.md"]) {
    const named = [...read(f).matchAll(/^```(?:bash|sh)\n([\s\S]*?)^```/gm)].flatMap((m) => [...(m[1] ?? "").matchAll(/(?<![\w.])v?\d+\.\d+\.\d+[\w.-]*/g)].map(([v]) => v));
    for (const v of named) versions[`${f}: ${v}`] = `v${v.replace(/^v/, "")}`;
    if (!read(f).includes(`charts/platypus --version ${RELEASE.slice(1)} `)) wrong.push(`${f}: helm install does not name ${RELEASE.slice(1)}`);
}
for (const [where, v] of Object.entries(versions)) if (v !== RELEASE) wrong.push(`${where} is ${v}, website/site.config.ts says ${RELEASE}`);

// The quick file is the full one with fewer choices.
if (quickImage !== image) wrong.push(`${QUICK}: image is ${quickImage}, ${FULL} has ${image}`);
for (const key of ["restart", "user", "read_only", "tmpfs", "cap_drop", "security_opt", "stop_grace_period", "healthcheck", "logging"])
    if (!isDeepStrictEqual(quick[key], full[key])) wrong.push(`${QUICK}: ${key} differs from ${FULL}`);

// The demo: a container gets nothing beyond this, and the hosts reach only the server.
const demoWrong = (name: string, text: string) => wrong.push(`${DEMO}: ${name}: ${text}`);
if (demo.services.server.image !== image) demoWrong("server", `image is not ${image}`);
for (const key of ["user", "read_only", "tmpfs", "stop_grace_period"]) if (!isDeepStrictEqual(demo.services.server[key], full[key])) demoWrong("server", `${key} differs from ${FULL}`);
const allowed = ["image", "user", "read_only", "tmpfs", "init", "hostname", "command", "environment", "healthcheck", "depends_on", "networks", "network_mode", "dns", "ports", "volumes", "configs", "cap_drop", "security_opt", "mem_limit", "cpus", "pids_limit", "stop_grace_period", "logging"];
for (const [name, s] of Object.entries(demo.services)) {
    for (const key of Object.keys(s)) if (!allowed.includes(key)) demoWrong(name, `${key} is new here: think about what it allows, then add it to the list in check-install.ts`);
    if (!isDeepStrictEqual(s.cap_drop, ["ALL"]) || !isDeepStrictEqual(s.security_opt, ["no-new-privileges:true"])) demoWrong(name, "has to drop all capabilities and new privileges");
    for (const key of ["mem_limit", "cpus", "pids_limit"]) if (!s[key]) demoWrong(name, `has no ${key}`);
    if (!/:[^:]*\d/.test(s.image)) demoWrong(name, `${s.image} has no version`);
    for (const v of s.volumes ?? []) if (typeof v !== "string" || !((v.split(":")[0] ?? "") in demo.volumes)) demoWrong(name, `${JSON.stringify(v)} is no named volume`);
    for (const c of s.configs ?? []) if (Object.keys(at(demo.configs, c.source) ?? {}).join() !== "content") demoWrong(name, "may only use configs whose text is in the file");
    const networks = s.network_mode ?? s.networks?.join();
    if (networks !== at({ password: "none", server: "browser,hosts" }, name) && networks !== "hosts") demoWrong(name, `is on ${networks}`);
    if (s.ports && (name !== "server" || s.ports.some((p) => !String(p).startsWith("127.0.0.1:")))) demoWrong(name, "may open no port, except the server on 127.0.0.1");
}
if (Object.values(demo.volumes).some(Boolean)) demoWrong("volumes", "must have no options");
if (demo.networks.hosts.internal !== true || demo.networks.hosts.driver_opts["com.docker.network.bridge.gateway_mode_ipv4"] !== "isolated") demoWrong("hosts", "has to be internal and isolated");
if (demo.networks.browser.driver_opts["com.docker.network.bridge.enable_ip_masquerade"] !== "false") demoWrong("browser", "must not masquerade");
for (const f of [DEMO, "docs/install.md", "docs/zh/install.md"]) for (const [url] of read(f).matchAll(/https:\/\/[\w.-]+\/(?:zh\/)?try\//g)) if (!url.startsWith(`${SITE}/`)) wrong.push(`${f}: ${url} is not on ${SITE}`);

// What the page names is there: files of the repository, image, volumes, settings.
for (const [, f = ""] of page.matchAll(/Platypus\/main\/([\w./-]+)/g)) if (!existsSync(path.join(REPO, f))) wrong.push(`docs/install.md: ${f} does not exist`);
for (const [, f = ""] of page.matchAll(/(?<=[\s])Platypus\/(deploy\/[\w./-]+)/g)) if (!existsSync(path.join(REPO, f))) wrong.push(`docs/install.md: ${f} does not exist`);
if (!page.includes(`  ${image}\n`)) wrong.push(`docs/install.md: docker run does not use ${image}`);
if (!page.includes(`--stop-timeout ${parseInt(full.stop_grace_period)} `)) wrong.push(`docs/install.md: --stop-timeout is not the stop_grace_period of ${FULL}`);
const options = read("internal/utils/config/config.go") + read("pkg/options/options.go");
for (const [name] of `${page}${defaults(read(QUICK))}${read(DEMO)}`.matchAll(/\bPLATYPUS_[A-Z_]+/g)) if (!options.includes(`env:"${name}"`)) wrong.push(`${name} is no setting of the server`);

// The quick start shows the same commands: the first ones of each way and the
// one for the secret, one by one when they start the single file.
const plain = (html: string) => html.replaceAll("&quot;", '"').replaceAll("&#39;", "'").replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&#38;", "&").replaceAll("&amp;", "&");
const ways = page.split(/^## /m).slice(1).flatMap((s) => {
    const [first, admin] = [0, 1].map((i) => s.split(/^(?:\*\*|<details>)/m)[i] ?? "").map((x) => x.match(/^```bash\n([\s\S]*?)\n```/m)?.[1]);
    return first ? [{ title: s.split("\n")[0], commands: admin ? [first, admin] : first.split("\n") }] : [];
});
if (ways.map((w) => w.title).join() !== "One file,Docker,Docker Compose,Helm") wrong.push("docs/install.md: the ways changed, src/layouts/Quickstart.astro has to follow");
const blocks = [...page.matchAll(/^```sh\n([\s\S]*?)\n```/gm)].flatMap((m) => m[1] ?? []);
const guest = blocks.find((b) => b.startsWith("docker run --rm "));
const [start, password, remove, images, ...rest] = blocks.filter((b) => b !== guest);
if (!guest || !images || rest.length) wrong.push('docs/install.md: the "sh" blocks changed, demoOf in src/lib/docs.ts has to follow');
const installing = [...ways.flatMap((w) => w.commands), ".\\platypus-server_windows_amd64.exe"]; // release.ts knows whether that file exists
for (const { name, wanted } of ["", "zh/"].flatMap((l) => [{ name: `${l}quickstart`, wanted: [...installing, guest ?? ""] }, { name: `${l}try`, wanted: [start, password, remove, images].map((c) => c ?? "") }])) {
    const file = path.join("website/dist", name, "index.html");
    if (!existsSync(path.join(REPO, file))) { wrong.push(`/${name}/ is not built: run pnpm build first`); continue; }
    const shown = [...read(file).matchAll(/ data-copy="([^"]*)"/g)].map((m) => plain(m[1] ?? ""));
    for (const c of wanted) if (!shown.includes(c)) wrong.push(`/${name}/ does not show this command of docs/install.md: ${c}`);
    for (const c of shown) if (!wanted.includes(c)) wrong.push(`/${name}/ shows a command that is not in docs/install.md: ${c}`);
}

if (wrong.length) { console.error(unique(wrong).join("\n")); process.exit(1); }
console.log(`install: page, quick start, demo, Compose files and chart agree on ${RELEASE}`);
