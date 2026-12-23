#!/usr/bin/env node
// The newest release on GitHub, for the download page. The build asks GitHub
// and writes the answer to .release.json; when GitHub does not answer in time
// or refuses, it takes data/release.json, the last answer that was saved.
//
//   node scripts/release.mjs --save    writes data/release.json, after a release
//   node scripts/release.mjs --check   the built pages name only files that exist
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { RELEASE, REPOSITORY } from "../site.config.mjs";

const WEB = fileURLToPath(new URL("..", import.meta.url));
const SAVED = path.join(WEB, "data/release.json");
export const CURRENT = path.join(WEB, ".release.json");
const API = `${REPOSITORY.replace("https://github.com/", "https://api.github.com/repos/")}/releases?per_page=30`;
const read = (f) => JSON.parse(readFileSync(f, "utf8"));

/** The newest release of version 2 or later in GitHub's list, or an error. */
export function newest(list) {
    const r = Array.isArray(list) && list.find((x) => !x.draft && /^v([2-9]|\d\d)[\w.-]*$/.test(x.tag_name));
    if (!r) throw new Error("no release of version 2 in the answer");
    const files = r.assets.map((a) => ({ name: a.name, size: a.size, sha256: a.digest?.replace(/^sha256:/, "") }));
    for (const f of files) if (!/^[\w.-]+$/.test(f.name) || !(f.size > 0) || !/^[0-9a-f]{64}$/.test(f.sha256)) throw new Error(`${r.tag_name}: "${f.name}" has no size or sha256`);
    // While a release is being uploaded, some of its files are missing.
    for (const start of ["platypus-server_", "platypus-agent_", "platypus-cli_", "checksums.txt", "checksums.txt.sig"]) if (!files.some((f) => f.name.startsWith(start))) throw new Error(`${r.tag_name} has no ${start} yet`);
    if (Number.isNaN(Date.parse(r.published_at))) throw new Error(`${r.tag_name} has no date`);
    return { tag: r.tag_name, prerelease: r.prerelease === true, date: r.published_at, files };
}

const LIMIT = 10_000;
async function ask() {
    const get = async () => {
        const answer = await fetch(API, { headers: { accept: "application/vnd.github+json" }, signal: AbortSignal.timeout(LIMIT) });
        if (!answer.ok) throw new Error(`GitHub answered ${answer.status}`);
        return newest(await answer.json());
    };
    // The signal does not end the wait for a proxy that stays silent.
    let timer;
    const late = new Promise((_, no) => { timer = setTimeout(() => no(new Error("GitHub did not answer in time")), LIMIT + 500); });
    return Promise.race([get(), late]).finally(() => clearTimeout(timer));
}

/** Writes .release.json for the build. Never fails because of GitHub. */
export async function prepareRelease() {
    let release, from = "GitHub";
    try { release = await ask(); } catch (e) { release = read(SAVED); from = `data/release.json (${e.message})`; }
    writeFileSync(CURRENT, JSON.stringify(release, null, 2) + "\n");
    console.log(`release: ${release.tag} from ${from}`);
}

/** What is wrong in a page, given the release it was made from. */
export function wrongFiles(html, release) {
    const text = html.replaceAll("<wbr>", "");
    const names = new Set(release.files.map((f) => f.name));
    const wrong = [];
    for (const [, tag, name] of text.matchAll(/\/releases\/download\/([^/"\s]+)\/([^"\s<]+)/g)) if (tag !== release.tag || !names.has(name)) wrong.push(`${tag}/${name}`);
    for (const [name] of text.matchAll(/platypus-(?:server|agent|cli)_\w+(?:\.exe)?|checksums\.txt(?:\.sig)?/g)) if (!names.has(name)) wrong.push(name);
    return [...new Set(wrong)];
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
    if (process.argv.includes("--save")) {
        const release = await ask();
        writeFileSync(SAVED, JSON.stringify(release, null, 2) + "\n");
        console.log(`data/release.json: ${release.tag}, ${release.files.length} files`);
    } else {
        const wrong = [], release = read(CURRENT), saved = read(SAVED);
        for (const page of ["download", "zh/download"]) {
            const file = path.join(WEB, "dist", page, "index.html");
            if (!existsSync(file)) wrong.push(`/${page}/ is not built`);
            else for (const name of wrongFiles(readFileSync(file, "utf8"), release)) wrong.push(`/${page}/ names ${name}, which ${release.tag} does not have`);
        }
        if (saved.tag !== RELEASE) wrong.push(`data/release.json has ${saved.tag}, site.config.mjs ${RELEASE}: run "pnpm release:save"`);
        if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
        console.log(`release: every file on the download pages is in ${release.tag}`);
    }
}
