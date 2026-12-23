#!/usr/bin/env node
// Runs before every build and writes what the pages and the servers read:
//
//   public/plugins/index.json and the packages it lists (from registry/ and .packages/)
//   public/docs-images/<version>/                       (from docs/screenshots)
//   .versions/<tag>/docs                                (from the git tags)
//   .release.json, .figures.json                        (from GitHub, or the copies in data/)
//   .usage.json                                          (from the receiver of the usage statistics, or the copy in data/)
//   .people.json, public/people/                         (from GitHub and Open Collective, or the copies in data/)
//
// A package that fails a check stops the build, so nothing unsigned is listed.
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { EMBEDDED, REPO, readTree, readBundle, systemPlugins, verify } from "./plugins.mjs";
import { FETCHED, fetchAll, pubFile, readEntries, safe } from "./registry.mjs";
import { prepareFigures } from "./figures.mjs";
import { preparePeople } from "./people.mjs";
import { prepareRelease } from "./release.mjs";
import { prepareUsage } from "./usage.mjs";
import { SITE } from "../site.config.mjs";

const WEB = path.join(REPO, "website");
const PACKAGES = path.join(WEB, ".packages");
const OUT = path.join(WEB, "public/plugins");

// ---- the marketplace index ----

for (const p of systemPlugins()) verify(p, path.join(EMBEDDED, "publisher.pub"));

rmSync(OUT, { recursive: true, force: true });
// The site serves its own copy of each reviewed package, so its author cannot
// change what was reviewed.
const { entries, wrong } = readEntries();
wrong.push(...(await fetchAll(entries)).wrong);
if (wrong.length) { console.error(wrong.map((w) => `registry: ${safe(w)}`).join("\n")); process.exit(1); }

const plugins = [];
for (const root of [FETCHED, PACKAGES]) for (const latest of readTree(root)) {
    for (const version of latest.versions) {
        const p = readBundle(path.join(root, latest.id, version));
        const v = verify(p, pubFile(root, latest.id));
        cpSync(p.dir, path.join(OUT, p.id, version), { recursive: true });
        const url = `${SITE}/plugins/${p.id}/${version}`;
        const m = p.manifest;
        plugins.push({
            // The fields of IndexEntry in internal/core/plugin/catalog.go.
            plugin_id: p.id, version, name: m.name, author: m.author?.name ?? "", license: m.license ?? "",
            homepage: m.homepage ?? "", description: (m.description ?? "").trim(), latest_version: latest.version,
            publisher_key_id: v.keyID, publisher_pubkey_b64: v.pubkeyB64,
            wasm_url: `${url}/${v.wasmName}`, signature_url: `${url}/${v.sigName}`, manifest_url: `${url}/plugin.yaml`,
            wasm_sha256_hex: v.wasmSHA256, capabilities: Object.keys(m.capabilities ?? {}),
            // Not read by servers yet; unknown fields are ignored.
            manifest_sha256_hex: v.manifestSHA256, os_targets: p.os,
        });
    }
}
// No package, no index: a server must not be pointed at an empty one.
if (plugins.length) writeFileSync(path.join(OUT, "index.json"), JSON.stringify({ generated_at_unix: Math.floor(Date.now() / 1000), plugins }, null, 2) + "\n");

await Promise.all([prepareRelease(), prepareFigures(), preparePeople(), prepareUsage()]);

// ---- the docs of each version ----

const { versions } = load(readFileSync(path.join(WEB, "data/docs.yaml"), "utf8"));
for (const v of versions) {
    let docs = path.join(REPO, "docs");
    if (v.tag) {
        const dir = path.join(WEB, ".versions", v.tag);
        docs = path.join(dir, "docs");
        if (!existsSync(docs)) {
            mkdirSync(dir, { recursive: true });
            const git = (...args) => execFileSync("git", ["-C", REPO, ...args], { stdio: ["ignore", "pipe", "pipe"] });
            // A shallow clone, as in CI, has no tags.
            try { git("rev-parse", "--verify", `refs/tags/${v.tag}`); } catch { git("fetch", "--depth=1", "origin", "tag", v.tag); }
            const tar = execFileSync("git", ["-C", REPO, "archive", v.tag, "docs"], { maxBuffer: 1 << 30 });
            execFileSync("tar", ["-x", "-C", dir], { input: tar });
        }
    }
    cpSync(path.join(docs, "screenshots"), path.join(WEB, "public/docs-images", v.id, "screenshots"), { recursive: true });
}
console.log(`index: ${plugins.length} packages; docs: ${versions.map((v) => v.id).join(", ")}`);
// A request to GitHub that was given up can keep its connection, and with it this script, open.
process.exit(0);
