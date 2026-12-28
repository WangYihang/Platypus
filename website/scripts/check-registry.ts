#!/usr/bin/env node
// Checks the registry of submitted plugins and prints what each new version
// asks for, for the person who reviews it (docs/plugins/PUBLISHING.md).
//
//   node scripts/check-registry.ts [--base <commit> | --pull <number>]
//
// With --base, the report covers what is new since that commit, and a version
// that was listed there must not have changed. Without it, it covers all.
// With --pull, it checks what a pull request would make of the registry, with
// the code that is here (scripts/pull.ts).
import { execFileSync } from "node:child_process";
import { appendFileSync, rmSync } from "node:fs";
import path from "node:path";
import { isDeepStrictEqual } from "node:util";
import { z } from "astro/zod";
import { REPO, parseJson } from "../src/lib/data.ts";
import { type Permission, builtinNames, capabilityMeta, everything, permissions } from "../src/lib/permissions.ts";
import { must, reason, unique } from "../src/lib/util.ts";
import { download } from "./download.ts";
import { systemPlugins } from "./plugins.ts";
import { type Pull, takePull } from "./pull.ts";
import { type CheckedBundle, type Entry, FETCHED, FILES, type Get, fetchAll, parseEntry, pubFile, readEntries, safe } from "./registry.ts";

const list = z.array(z.string()).optional();
/** One line of scripts/inspect-plugin. With an error, nothing else in it counts. */
const Answer = z.union([z.object({ error: z.string() }), z.object({
    error: z.undefined().optional(), id: z.string(), version: z.string(), name: z.string(), author: z.string(), os: z.array(z.string()).nullable(),
    capabilities: z.array(z.object({ family: z.string(), paths: list, commands: list, hosts: list })).nullable(), secrets: z.array(z.string()).nullable(),
})]);
type Answer = z.infer<typeof Answer>;

// What the agent's own code makes of the packages (scripts/inspect-plugin).
export function askAgent(pub: string, dirs: string[]): Answer[] {
    const out = execFileSync("go", ["run", "./website/scripts/inspect-plugin", pub, ...dirs], { cwd: REPO, encoding: "utf8", maxBuffer: 1 << 26, stdio: ["ignore", "pipe", "inherit"] });
    return out.trim().split("\n").map((line) => parseJson(Answer, line, "inspect-plugin"));
}

// scopes is { family: [what it is limited to] }, without the log every plugin has.
const scopes = (caps: Pick<Permission, "family" | "scope">[]): Record<string, string[]> => Object.fromEntries(caps.filter((c) => c.family !== "log").map((c): [string, string[]] => [c.family, c.scope]).sort(([a], [b]) => a.localeCompare(b)));

// disagreement: the pages must show what the agent enforces, so the two ways
// to read the manifest have to give the same.
export function disagreement(p: CheckedBundle, agent: Answer) {
    if (agent.error !== undefined) return `an agent refuses it: ${agent.error}`;
    const ours = { id: p.id, version: p.version, name: p.manifest.name, author: p.manifest.author.name, os: p.os, may: scopes(permissions(p.manifest)) };
    const its = { id: agent.id, version: agent.version, name: agent.name, author: agent.author, os: agent.os, may: scopes((agent.capabilities ?? []).map(({ family, paths, commands, hosts }) => ({ family, scope: paths ?? commands ?? hosts ?? [] }))) };
    return isDeepStrictEqual(ours, its) ? undefined : "an agent reads plugin.yaml differently than the website: write it without YAML anchors, tags and unknown fields";
}

// report describes one version, against the version before it.
export function report(p: CheckedBundle, before?: CheckedBundle, notes: string[] = [], secrets: string[] = []) {
    const may = permissions(p.manifest);
    notes.push(...disguises(p));
    const lines = [
        `name       ${safe(p.manifest.name)}`,
        `publisher  ${safe(p.manifest.author.name)}, key ${p.checked.keyID}`,
        `systems    ${p.os.join(", ")}`,
        "",
        may.length ? "It may:" : "It asks for nothing: no files, no commands, no network.",
        ...may.flatMap((c) => [`  ${c.riskLabel.toUpperCase()}: ${c.label}. ${c.summary}`, ...c.scope.map((s) => `      - ${safe(s, true)}`)]),
        ...(secrets.length ? ["It can be given secrets of a project, in the settings:", ...secrets.map((s) => `      - ${safe(s, true)}`)] : []),
    ];
    if (before) {
        const now = scopes(may), old = scopes(permissions(before.manifest)), changes: string[] = [];
        for (const family of unique([...Object.keys(old), ...Object.keys(now)])) {
            const { label } = capabilityMeta(family, "en");
            if (!old[family]) changes.push(`+ NEW PERMISSION: ${label}`);
            if (!now[family]) changes.push(`- no longer: ${label}`);
            for (const s of now[family] ?? []) if (!old[family]?.includes(s)) changes.push(`+ ${label}: ${safe(s, true)}`);
            for (const s of old[family] ?? []) if (!now[family]?.includes(s)) changes.push(`- ${label}: ${safe(s, true)}`);
        }
        for (const s of p.os) if (!before.os.includes(s)) changes.push(`+ system: ${s}`);
        lines.push("", `Compared with ${before.version}:`, ...(changes.length ? changes : ["the same permissions and systems"]).map((c) => `  ${c}`));
        if (p.checked.wasmSHA256 === before.checked.wasmSHA256) notes.push(`The code is that of ${before.version}: only plugin.yaml is new.`);
    }
    for (const c of may) if (everything(c.scope)) notes.push(`"${c.label}" has no limit: ${everything(c.scope)}`);
    if (notes.length) lines.push("", "Look at:", ...notes.map((n) => `  ! ${n}`));
    return [`${p.id} ${p.version}`, ...lines.map((l) => (l ? `  ${l}` : ""))].join("\n");
}

// compare returns the versions that are new since `old`, what must not have
// changed, and what a reviewer should know. `others` are the ids of the plugins
// that were there and have the same key.
export function compare(entry: Entry, old?: Entry, others: string[] = []): { fresh: string[]; wrong: string[]; notes: string[] } {
    if (!old) return { fresh: entry.versions.map((v) => v.version), wrong: [], notes: [`The first submission of this plugin. ${others.length ? `Its key also signs ${others.join(", ")}.` : "Its key is new here."}`] };
    const wrong: string[] = [], notes: string[] = [], withdrawn = entry.withdrawn ?? [];
    for (const w of old.withdrawn ?? []) if (!withdrawn.some((x) => x.version === w.version)) wrong.push(`${entry.id} ${w.version}: was withdrawn, and has to stay in \`withdrawn\``);
    for (const w of withdrawn) if (!old.withdrawn?.some((x) => x.version === w.version)) notes.push(`WITHDRAWN: ${w.version}: ${safe(w.reason)}`);
    for (const v of old.versions) {
        const now = entry.versions.find((x) => x.version === v.version);
        if (!now && withdrawn.some((x) => x.version === v.version)) continue;
        if (!now) notes.push(`${v.version} is not listed any more, and not withdrawn: hosts that have it will not say so.`);
        else if (FILES.some((f) => now[f].sha256 !== v[f].sha256)) wrong.push(`${entry.id} ${v.version}: was reviewed with other files. A change needs a new version`);
    }
    if (entry.public_key !== old.public_key) notes.push("THE PUBLISHER'S KEY HAS CHANGED. Wait 14 days, and ask the publisher by another way than GitHub; hosts that have the plugin must approve the new key.");
    if (entry.repository !== old.repository) notes.push(`The repository was ${safe(old.repository, true)}.`);
    return { fresh: entry.versions.map((v) => v.version).filter((v) => !old.versions.some((x) => x.version === v)), wrong, notes };
}

// keyInRepository says what is wrong when the repository of an entry does not
// have its key. Only the account that is in the id can put it there.
export async function keyInRepository(entry: Entry, get: Get = download): Promise<string | undefined> {
    const from = `${entry.repository.replace("https://github.com/", "https://raw.githubusercontent.com/")}/HEAD/platypus-plugin.pub`;
    try {
        const lines = (await get(from, { limit: 1024 })).toString("utf8").split("\n").map((l) => l.trim());
        return lines.includes(entry.public_key) ? undefined : `${entry.id}: ${from} has another key`;
    } catch (e) { return `${entry.id}: the repository must have the key in platypus-plugin.pub: ${reason(e)}`; }
}

/** What alike compares. */
export interface Named { id: string; manifest: { name: string } }
// alike returns the plugins whose name a reader may take for that of p.
export function alike(p: Named, all: Named[]): string[] {
    const plain = (name: string) => name.normalize("NFKD").toLowerCase().replace(/\((system|linux|darwin|windows)\)$/, "").replace(/[^\p{L}\p{N}]/gu, "");
    return unique(all.filter((q) => q.id !== p.id && plain(q.manifest.name) === plain(p.manifest.name)).map((q) => q.id));
}

// disguises returns what makes a name look like something it is not. Letters of
// other alphabets may be honest, so a person decides.
export function disguises({ manifest: { name, author } }: { manifest: { name: string; author: { name: string } } }): string[] {
    return [["name", name], ["publisher", author.name]].flatMap(([what, text = ""]) => [
        ...(/[^\p{ASCII}\p{Script=Han}]/u.test(text.normalize("NFKC")) ? [`The ${what} has letters that can look like others: ${safe(text, true)}`] : []),
        ...(/platypus/i.test(text.normalize("NFKC")) ? [`The ${what} has "Platypus" in it.`] : []),
    ]);
}

const git = (...args: string[]) => execFileSync("git", ["-C", REPO, ...args], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] });

async function main() {
    const [, , how, which] = process.argv;
    let pull: Pull | undefined;
    try { if (how === "--pull") pull = takePull(which ?? ""); } catch (e) { console.error(`The pull request cannot be read. ${reason(e).split("\n")[0]}`); process.exitCode = 1; return; }
    try { await check(how, which, pull); } finally { if (pull) rmSync(pull.dir, { recursive: true, force: true }); }
}

async function check(how?: string, which?: string, pull?: Pull) {
    // The files of a pull request stay out of the working tree.
    const root = pull ? path.join(pull.dir, "packages") : FETCHED;
    const base = pull?.base ?? (how === "--base" ? git("rev-parse", "--verify", "--end-of-options", `${which}^{commit}`).trim() : undefined);
    const { entries, wrong } = readEntries(pull?.entries);
    wrong.push(...(pull?.wrong ?? []));
    const got = await fetchAll(entries, { root });
    wrong.push(...got.wrong);
    const said: string[] = [];
    const all = [...[...got.packages.values()].flat(), ...systemPlugins(), ...builtinNames];
    const listed = new Set(!base ? [] : git("ls-tree", "--name-only", base, "website/registry/").trim().split("\n").map((f) => path.basename(f, ".yaml")).filter((n) => n && n !== "schema.json"));
    for (const entry of entries) {
        const old = listed.has(entry.id) ? parseEntry(`${entry.id}.yaml`, git("show", `${base}:website/registry/${entry.id}.yaml`)) : undefined;
        const { fresh, wrong: changed, notes } = compare(entry, old, entries.filter((e) => e !== entry && listed.has(e.id) && e.public_key === entry.public_key).map((e) => e.id));
        wrong.push(...changed);
        if (fresh.length || entry.public_key !== old?.public_key) wrong.push(...[await keyInRepository(entry)].filter((w) => w !== undefined));
        const packages = got.packages.get(entry.id) ?? [];
        const agent = packages.length ? askAgent(pubFile(root, entry.id), packages.map((p) => p.dir)) : [];
        packages.forEach((p, i) => {
            const why = disagreement(p, must(agent[i], `the agent's answer about ${p.id}`));
            if (why) wrong.push(`${p.id} ${p.version}: ${why}`);
            else if (fresh.includes(p.version)) said.push(report(p, packages[i + 1], [...notes, ...alike(p, all).map((id) => `${id} has the same name.`), `Repository: ${safe(entry.repository, true)}`], agent[i]?.error === undefined ? agent[i]?.secrets ?? [] : []));
        });
        if (!fresh.length && notes.length) said.push([`${entry.id}, no new version`, ...notes.map((n) => `  ! ${n}`)].join("\n"));
    }
    for (const id of listed) if (!entries.some((e) => e.id === id)) said.push(`${safe(id)} is not in the registry any more, or its file is wrong`);
    if (wrong.length) said.push(["WRONG", ...wrong.map((w) => `  ! ${safe(w)}`)].join("\n"));
    if (pull) said.push(`Checked commit ${pull.head}.${wrong.length ? "" : " Merge that one: a later push was not checked."}`);
    said.push(`registry: ${entries.length} plugins, ${[...got.packages.values()].flat().length} packages, ${wrong.length ? `${wrong.length} problems` : "all consistent"}`);
    const text = said.join("\n\n");
    console.log(text);
    // No line of the text can end the block: a fence needs its own line, and
    // each line above starts with ours.
    if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, `~~~~text\n${text}\n~~~~\n`);
    if (wrong.length) process.exitCode = 1;
}

if (import.meta.main ?? process.argv[1] === import.meta.filename) await main();
