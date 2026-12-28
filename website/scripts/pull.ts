// Takes the registry as a pull request would leave it. Only the text of the
// entries is read out of git: nothing of the pull request is checked out or run,
// so a changed script in it changes nothing here.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { REPO } from "../src/lib/data.ts";
import { safe } from "./registry.ts";

const FOLDER = "website/registry/";

/** The commit it is compared with, its own, a folder for its files with the entries in `entries`, and what is wrong with the list of changed files. */
export interface Pull { base: string; head: string; dir: string; entries: string; wrong: string[] }

export function takePull(number: string, repo = REPO): Pull {
    if (!/^[1-9]\d*$/.test(number)) throw new Error("say the number of the pull request, such as 123");
    const git = (...args: string[]) => execFileSync("git", ["-C", repo, ...args], { encoding: "utf8", maxBuffer: 1 << 26, stdio: ["ignore", "pipe", "inherit"] });
    const fetched = (ref: string) => { git("fetch", "--quiet", "--no-tags", "origin", ref); return git("rev-parse", "FETCH_HEAD").trim(); };
    const base = fetched("refs/heads/main"), head = fetched(`refs/pull/${number}/head`);
    // What a merge gives, without doing it. A conflict is an error.
    const tree = git("merge-tree", "--write-tree", "--no-messages", base, head).trim();
    const changed = git("diff", "--name-only", "--no-renames", "-z", base, tree).split("\0").filter(Boolean);
    const others = changed.filter((f) => !/^website\/registry\/[^/]+\.yaml$/.test(f)), wrong: string[] = [];
    if (others.length) wrong.push(`the pull request changes files outside the entries of the registry, which were not looked at: ${others.map((f) => safe(f, true)).join(", ")}`);
    else if (changed.length !== 1) wrong.push(`the pull request changes ${changed.length} entries, not one: ${changed.map((f) => safe(f, true)).join(", ")}`);
    const dir = mkdtempSync(path.join(tmpdir(), "platypus-pull-")), entries = path.join(dir, "entries");
    mkdirSync(entries);
    for (const line of git("ls-tree", "-z", tree, FOLDER).split("\0").filter(Boolean)) {
        const [about = "", file = ""] = line.split("\t"), [mode, , blob = ""] = about.split(" "), name = path.basename(file);
        if (mode !== "100644" || !/^[\w.-]+$/.test(name)) wrong.push(`${safe(file, true)} is not a plain file`);
        else writeFileSync(path.join(entries, name), git("cat-file", "blob", blob));
    }
    return { base, head, dir, entries, wrong };
}
