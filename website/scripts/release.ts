#!/usr/bin/env node
// The newest release on GitHub, for the download page. The build asks GitHub
// and writes the answer to .release.json; when GitHub does not answer in time
// or refuses, it takes data/release.json, the last answer that was saved.
//
//   node scripts/release.ts --save    writes data/release.json, after a release
//   node scripts/release.ts --check   the built pages name only files that exist
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { z } from "astro/zod";
import { Release, WEB, checked, readJson, readRelease } from "../src/lib/data.ts";
import { unique } from "../src/lib/util.ts";
import { github, orSaved, writeJson } from "./github.ts";
import { RELEASE } from "../site.config.ts";

const SAVED = "website/data/release.json";
const Releases = z.array(z.object({
    tag_name: z.string(), draft: z.boolean(), prerelease: z.boolean(), published_at: z.string().nullable(),
    assets: z.array(z.object({ name: z.string(), size: z.number(), digest: z.string().nullish() })),
}));

/** The highest final release of version 2 or later in GitHub's list, a pre-release while there is none, or an error. */
export function newest(answer: unknown): Release {
    const all = checked(Releases, answer, "the answer").filter((x) => !x.draft && /^v([2-9]|\d\d)[\w.-]*$/.test(x.tag_name));
    // Not the first: a repair of an older version may have come later.
    const r = all.filter((x) => !x.prerelease).sort((a, b) => b.tag_name.localeCompare(a.tag_name, "en", { numeric: true }))[0] ?? all[0];
    if (!r) throw new Error("no release of version 2 in the answer");
    const files = r.assets.map((a) => ({ name: a.name, size: a.size, sha256: a.digest?.replace(/^sha256:/, "") ?? "" }));
    for (const f of files) if (!/^[\w.-]+$/.test(f.name) || !(f.size > 0) || !/^[0-9a-f]{64}$/.test(f.sha256)) throw new Error(`${r.tag_name}: "${f.name}" has no size or sha256`);
    // While a release is being uploaded, some of its files are missing.
    for (const start of ["platypus-server_", "platypus-agent_", "platypus-cli_", "checksums.txt", "checksums.txt.sig"]) if (!files.some((f) => f.name.startsWith(start))) throw new Error(`${r.tag_name} has no ${start} yet`);
    if (!r.published_at || Number.isNaN(Date.parse(r.published_at))) throw new Error(`${r.tag_name} has no date`);
    return { tag: r.tag_name, prerelease: r.prerelease, date: r.published_at, files };
}

const ask = async () => newest(await github("/releases?per_page=30"));

/** Writes .release.json for the build. Never fails because of GitHub. */
export const prepareRelease = () => orSaved("release", Release, ask, (r) => r.tag);

/** What is wrong in a page, given the release it was made from. */
export function wrongFiles(html: string, release: Release) {
    const text = html.replaceAll("<wbr>", "");
    const names = new Set(release.files.map((f) => f.name));
    const wrong: string[] = [];
    for (const [, tag = "", name = ""] of text.matchAll(/\/releases\/download\/([^/"\s]+)\/([^"\s<]+)/g)) if (tag !== release.tag || !names.has(name)) wrong.push(`${tag}/${name}`);
    for (const [name] of text.matchAll(/platypus-(?:server|agent|cli)_\w+(?:\.exe)?|checksums\.txt(?:\.sig)?/g)) if (!names.has(name)) wrong.push(name);
    return unique(wrong);
}

if (process.argv[1] === import.meta.filename) {
    if (process.argv.includes("--save")) {
        const release = await ask();
        writeJson(SAVED, release);
        console.log(`data/release.json: ${release.tag}, ${release.files.length} files`);
    } else {
        const wrong: string[] = [], release = readRelease(), saved = readJson(Release, SAVED);
        for (const page of ["download", "zh/download", "quickstart", "zh/quickstart", "try", "zh/try"]) {
            const file = path.join(WEB, "dist", page, "index.html");
            if (!existsSync(file)) wrong.push(`/${page}/ is not built`);
            else for (const name of wrongFiles(readFileSync(file, "utf8"), release)) wrong.push(`/${page}/ names ${name}, which ${release.tag} does not have`);
        }
        if (saved.tag !== RELEASE) wrong.push(`data/release.json has ${saved.tag}, site.config.ts ${RELEASE}: run "pnpm release:save"`);
        if (wrong.length) { console.error(wrong.join("\n")); process.exit(1); }
        console.log(`release: every file on the download pages and in the quick start is in ${release.tag}`);
    }
}
