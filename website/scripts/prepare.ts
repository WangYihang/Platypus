#!/usr/bin/env node
// Runs before every build and writes what the pages and the servers read:
//
//   public/plugins/index.json, its signature and the packages it lists (from data/plugin-index.json)
//   public/docs-images/<version>/                       (from docs/screenshots and docs/zh/screenshots)
//   .versions/<tag>/docs, and which of its translations are older than the English (from the git tags)
//   .release.json, .figures.json                        (from GitHub, or the copies in data/)
//   .downloads.json                                     (from the website that is online, or the copy in data/)
//   .people.json, public/people/                         (from GitHub and Open Collective, or the copies in data/)
//   .usage.json                                         (from the receiver of the usage statistics, once there is one)
//
// A package that fails a check stops the build, and so does an index that is not signed.
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readFileSync, rmSync } from "node:fs";
import path from "node:path";
import { PLUGIN_INDEX, RECORD, REPO, WEB, directoryIsOpen, readDocs, readPluginIndex } from "../src/lib/data.ts";
import { reason } from "../src/lib/util.ts";
import { EMBEDDED, systemPlugins, verify, verifyIndex } from "./plugins.ts";
import { fetchAll, indexed, readEntries, safe } from "./registry.ts";
import { prepareDownloads } from "./downloads.ts";
import { prepareFigures } from "./figures.ts";
import { preparePeople } from "./people.ts";
import { prepareRelease } from "./release.ts";
import { prepareUsage } from "./usage.ts";

const OUT = path.join(WEB, "public/plugins");

// ---- the marketplace index ----

for (const p of systemPlugins()) verify(p, path.join(EMBEDDED, "publisher.pub"));

rmSync(OUT, { recursive: true, force: true });
// The site passes the signed index on as it is, with its own copy of each
// package, so that its author cannot change what was reviewed.
await Promise.all([prepareRelease(), prepareDownloads()]);
const file = path.join(REPO, PLUGIN_INDEX), signed = existsSync(file), open = directoryIsOpen();
const stop = (why: string): never => { console.error(`\nThe website is NOT built, and the one that is online stays as it is.\n${why}\n`); process.exit(1); };
if (signed) try { verifyIndex(readFileSync(file), readFileSync(`${file}.minisig`, "utf8")); } catch (e) {
    stop(`${PLUGIN_INDEX}: ${reason(e)}\nServers would refuse it. Sign it again with scripts/task plugins:index and commit both files (docs/plugins/SIGNING.md).`);
}
const index = open ? readPluginIndex() : { plugins: [] };
const { packages, wrong } = await fetchAll(indexed(index, readEntries().entries));
if (wrong.length) stop(wrong.map((w) => `plugin index: ${safe(w)}`).join("\n"));
for (const p of [...packages.values()].flat()) cpSync(p.dir, path.join(OUT, p.id, p.version), { recursive: true });
// Also one that lists nothing: it can withdraw what servers have.
if (open && signed) for (const end of ["", ".minisig"]) cpSync(file + end, path.join(OUT, `index.json${end}`), { recursive: true });

await Promise.all([prepareFigures(), preparePeople(), prepareUsage()]);

// ---- the docs of each version ----

const { versions } = readDocs();
for (const v of versions) {
    let docs = path.join(REPO, "docs");
    if (v.tag) {
        const dir = path.join(WEB, ".versions", v.tag);
        docs = path.join(dir, "docs");
        if (!existsSync(docs)) {
            mkdirSync(dir, { recursive: true });
            const git = (...args: string[]) => execFileSync("git", ["-C", REPO, ...args], { stdio: ["ignore", "pipe", "pipe"] });
            // A shallow clone, as in CI, has no tags.
            try { git("rev-parse", "--verify", `refs/tags/${v.tag}`); } catch { git("fetch", "--depth=1", "origin", "tag", v.tag); }
            // The first releases have no translations, and no record of them.
            const record = git("ls-tree", v.tag, RECORD).length ? [RECORD] : [];
            const tar = execFileSync("git", ["-C", REPO, "archive", v.tag, "docs", ...record], { maxBuffer: 1 << 30 });
            execFileSync("tar", ["-x", "-C", dir], { input: tar });
        }
    }
    const images = path.join(WEB, "public/docs-images", v.id);
    rmSync(images, { recursive: true, force: true });
    for (const dir of ["screenshots", "zh/screenshots"]) if (existsSync(path.join(docs, dir))) cpSync(path.join(docs, dir), path.join(images, dir), { recursive: true });
}
console.log(`index: ${open ? `${index.plugins.length} packages` : "waits for its release"}; docs: ${versions.map((v) => v.id).join(", ")}`);
// A request to GitHub that was given up can keep its connection, and with it this script, open.
process.exit(0);
