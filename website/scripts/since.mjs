#!/usr/bin/env node
// Writes data/since.json: which release first had each feature on each system.
// Run it after a release ("pnpm since"); it needs the git tags. The website
// reads the file only, so it builds in a clone without tags.
//
// A feature of a plugin is in a release when that release embeds the plugin,
// for that operating system, with the methods the feature uses. That it was
// in a release does not say that somebody tested it then.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { REPO, byVersion } from "./plugins.mjs";
import { rows, targets } from "../src/lib/matrix.mjs";

export const FILE = path.join(REPO, "website/data/since.json");
const BUNDLES = "internal/server/sysplugins/embedded/system-plugins";

// The core features have no plugin of their own. They need these methods, or a
// file of the source, of which the second item is a part of the text.
const CORE = {
    install: { file: "internal/api/install_downloaders.go" },
    link: { file: "internal/agent/enroll_client.go" },
    terminal: { methods: { "sys-process": ["open"] } },
    exec: { methods: { "sys-process": ["exec"] } },
    files: { methods: { "sys-files-read": ["list_dir", "read"], "sys-files-write": ["write", "rename", "delete"] } },
    usage: { file: "internal/agent/usage/usage.go" },
    reboot: { methods: { "sys-cron-reboot-linux": ["install_reboot"] } },
    "disk-space": { file: "internal/agent/diskspace/diskspace.go" },
    backups: { methods: { "sys-files-read": ["newest_files"] } },
    "file-integrity": { methods: { "sys-files-read": ["hash_files", "file_contents"] } },
    // Agents before this error asked for a path that no server had.
    upgrade: { file: "internal/agent/upgrade_stream.go", text: "artifact_not_a_binary" },
};
// What was there and did not work on one system, by CHANGELOG.md.
const ALSO = {
    terminal: {
        windows: { file: "internal/agent/plugin/pty_windows.go" },
        alpine: { file: "internal/operations/ops_terminal.go", text: "/bin/sh" }, // before: only /bin/bash
    },
    packages: { suse: { plugin: "sys-pkg-linux", version: "1.1.1" } },
};

const git = (...args) => execFileSync("git", ["-C", REPO, ...args], { encoding: "utf8", maxBuffer: 1 << 28, stdio: ["ignore", "pipe", "ignore"] });
// v2.0.0-rc.2 comes before v2.0.0.
const order = (tag) => (tag.includes("-") ? tag : `${tag}-zz`);
export const localTags = () => { try { return git("tag", "-l", "v2.*").split("\n").filter(Boolean).sort((a, b) => byVersion(order(a), order(b))); } catch { return []; } };

// What one release has: its files and the manifests of its plugins.
function release(tag) {
    const files = new Set(git("ls-tree", "-r", "--name-only", tag).split("\n"));
    const plugins = new Map([...files].filter((f) => f.startsWith(BUNDLES) && f.endsWith("/plugin.yaml")).sort(byVersion).map((f) => {
        const m = load(git("show", `${tag}:${f}`));
        return [m.id.replace("com.platypus.", ""), { version: m.version, os: m.runtime.os_targets ?? [], methods: [...(m.rpc ?? []), ...(m.streams ?? [])].map((x) => x.name) }];
    }));
    const methods = (name, wanted, os) => {
        const p = plugins.get(name);
        return Boolean(p) && (!p.os.length || p.os.includes(os)) && wanted.every((m) => p.methods.includes(m));
    };
    return (need, os) =>
        (!need.file || (files.has(need.file) && (!need.text || git("show", `${tag}:${need.file}`).includes(need.text)))) &&
        (!need.plugin || byVersion(plugins.get(need.plugin)?.version ?? "0", need.version) >= 0) &&
        Object.entries(need.methods ?? {}).every(([name, wanted]) => methods(name, wanted, os));
}

function needOf(row, cell) {
    if (CORE[row.id]) return CORE[row.id];
    if (!cell.plugin) throw new Error(`${row.id}: say in scripts/since.mjs how to find it in a release`);
    const { manifest, platforms, id } = cell.plugin;
    const probes = [platforms.probe ?? []].flat().map((p) => p.method);
    return { methods: { [id.replace("com.platypus.", "")]: probes.length ? probes : [...(manifest.rpc ?? []), ...(manifest.streams ?? [])].map((m) => m.name) } };
}

/** The content of since.json, from these tags. */
export function since(tags) {
    const log = readFileSync(path.join(REPO, "CHANGELOG.md"), "utf8");
    const has = tags.map(release);
    const features = {};
    for (const row of rows) for (const t of targets) {
        const cell = row.cells[t.id];
        if (cell.status === "none") continue;
        const needs = [needOf(row, cell), ALSO[row.id]?.[t.id]].filter(Boolean);
        const first = tags[has.findIndex((ok) => needs.every((n) => ok(n, t.os)))];
        if (first) (features[row.id] ??= {})[t.id] = first;
    }
    const day = (tag) => log.match(new RegExp(`^## ${tag.replaceAll(".", "\\.")} \\((\\d{4}-\\d\\d-\\d\\d)\\)`, "m"))?.[1] ?? git("log", "-1", "--format=%cs", tag).trim();
    return { releases: tags.map((tag) => ({ tag, date: day(tag) })), features };
}

if (process.argv[1] === import.meta.filename) {
    const tags = localTags();
    if (!tags.length) { console.error("no tags here: git fetch origin --tags"); process.exit(1); }
    const data = since(tags);
    writeFileSync(FILE, JSON.stringify(data, null, 2) + "\n");
    console.log(`since: ${tags.join(", ")}`);
}
