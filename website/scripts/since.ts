#!/usr/bin/env node
// Writes data/since.json: which release first had each feature on each system.
// Run it after a release ("pnpm since"); it needs the git tags. The website
// reads the file only, so it builds in a clone without tags.
//
// A feature of a plugin is in a release when that release embeds the plugin,
// for that operating system, with the methods the feature uses. That it was
// in a release does not say that somebody tested it then.
import { execFileSync } from "node:child_process";
import { Manifest, type Os, REPO, SINCE, type Since, parseYaml, read } from "../src/lib/data.ts";
import { type Cell, type Row, cellOf, rows, targets } from "../src/lib/matrix.ts";
import { at, listOf } from "../src/lib/util.ts";
import { writeJson } from "./github.ts";
import { byVersion, short } from "./plugins.ts";

const BUNDLES = "internal/server/sysplugins/embedded/system-plugins";

// The core features have no plugin of their own. They need these methods, or a
// file of the source, of which the second item is a part of the text.
/** What a release must have. */
interface Need { file?: string; text?: string; plugin?: { name: string; version: string }; methods?: Record<string, string[]> }
const CORE: Record<string, Need> = {
    install: { file: "internal/api/install_downloaders.go" },
    link: { file: "internal/agent/enroll_client.go" },
    terminal: { methods: { "sys-process": ["open"] } },
    exec: { methods: { "sys-process": ["exec"] } },
    files: { methods: { "sys-files-read": ["list_dir", "read"], "sys-files-write": ["write", "rename", "delete"] } },
    usage: { file: "internal/agent/usage/usage.go" },
    reboot: { methods: { "sys-cron-reboot-linux": ["install_reboot"] } },
    "disk-space": { file: "internal/agent/diskspace/diskspace.go" },
    "ssh-tools": { file: "internal/agent/sshserve/serve.go" },
    "port-forwarding": { file: "internal/forward/dial.go" },
    backups: { methods: { "sys-files-read": ["newest_files"] } },
    "file-integrity": { methods: { "sys-files-read": ["hash_files", "file_contents"] } },
    // Agents before this error asked for a path that no server had.
    upgrade: { file: "internal/agent/upgrade_stream.go", text: "artifact_not_a_binary" },
};
// What was there and did not work on one system, by CHANGELOG.md.
const ALSO: Record<string, Record<string, Need>> = {
    terminal: {
        windows: { file: "internal/agent/plugin/pty_windows.go" },
        alpine: { file: "internal/operations/ops_terminal.go", text: "/bin/sh" }, // before: only /bin/bash
    },
    packages: { suse: { plugin: { name: "sys-pkg-linux", version: "1.1.1" } } },
};

const git = (...args: string[]) => execFileSync("git", ["-C", REPO, ...args], { encoding: "utf8", maxBuffer: 1 << 28, stdio: ["ignore", "pipe", "ignore"] });
// v2.0.0-rc.2 comes before v2.0.0.
const order = (tag: string) => (tag.includes("-") ? tag : `${tag}-zz`);
export const localTags = () => { try { return git("tag", "-l", "v2.*").split("\n").filter(Boolean).sort((a, b) => byVersion(order(a), order(b))); } catch { return []; } };

// What one release has: its files and the manifests of its plugins.
const methodsOf = (m: Pick<Manifest, "rpc" | "streams">) => [...(m.rpc ?? []), ...(m.streams ?? [])].map((x) => x.name);
function release(tag: string) {
    const files = new Set(git("ls-tree", "-r", "--name-only", tag).split("\n"));
    const plugins = new Map([...files].filter((f) => f.startsWith(BUNDLES) && f.endsWith("/plugin.yaml")).sort(byVersion).map((f) => {
        const m = parseYaml(Manifest, git("show", `${tag}:${f}`), `${tag}:${f}`);
        return [short(m.id), { version: m.version, os: m.runtime.os_targets ?? [], methods: methodsOf(m) }] as const;
    }));
    const methods = (name: string, wanted: string[], os: Os) => {
        const p = plugins.get(name);
        return p !== undefined && (!p.os.length || p.os.includes(os)) && wanted.every((m) => p.methods.includes(m));
    };
    return (need: Need, os: Os) =>
        (!need.file || (files.has(need.file) && (!need.text || git("show", `${tag}:${need.file}`).includes(need.text)))) &&
        (!need.plugin || byVersion(plugins.get(need.plugin.name)?.version ?? "0", need.plugin.version) >= 0) &&
        Object.entries(need.methods ?? {}).every(([name, wanted]) => methods(name, wanted, os));
}

function needOf(row: Row, cell: Cell): Need {
    const core = at(CORE, row.id);
    if (core) return core;
    if (!cell.plugin) throw new Error(`${row.id}: say in scripts/since.ts how to find it in a release`);
    const { manifest, platforms, id } = cell.plugin;
    const probes = listOf(platforms.probe).flatMap((p) => p.method ?? []);
    return { methods: { [short(id)]: probes.length ? probes : methodsOf(manifest) } };
}

/** The content of since.json, from these tags. */
export function since(tags: string[]): Since {
    const log = read("CHANGELOG.md");
    const has = tags.map(release);
    const features: Since["features"] = {};
    for (const row of rows) for (const t of targets) {
        const cell = cellOf(row, t);
        if (cell.status === "none") continue;
        const needs = [needOf(row, cell), ALSO[row.id]?.[t.id]].filter((n) => n !== undefined);
        const first = tags[has.findIndex((ok) => needs.every((n) => ok(n, t.os)))];
        if (first) (features[row.id] ??= {})[t.id] = first;
    }
    const day = (tag: string) => log.match(new RegExp(`^## ${tag.replaceAll(".", "\\.")} \\((\\d{4}-\\d\\d-\\d\\d)\\)`, "m"))?.[1] ?? git("log", "-1", "--format=%cs", tag).trim();
    return { releases: tags.map((tag) => ({ tag, date: day(tag) })), features };
}

if (process.argv[1] === import.meta.filename) {
    const tags = localTags();
    if (!tags.length) { console.error("no tags here: git fetch origin --tags"); process.exit(1); }
    writeJson(SINCE, since(tags));
    console.log(`since: ${tags.join(", ")}`);
}
