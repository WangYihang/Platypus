import { type File, textOf } from "./files";
import type { Host } from "./host";
import { hex } from "./random";
import { plant, withMeta } from "./spec";

interface Repo {
    owner: string;
    /** When it was last committed to, and when it last asked the other side. */
    at: number;
    fetched?: number;
    remote?: string;
    branch?: string;
    mode?: number;
}

/** What git keeps beside the files: enough to say where it stands. */
export function plantRepo({ files }: Host, path: string, { owner, at, fetched, remote, branch = "main", mode }: Repo) {
    const commit = `${hex(`${remote ?? path} ${branch}`, 40)}\n`;
    const config = `[core]\n\trepositoryformatversion = 0\n\tbare = false\n${remote ? `[remote "origin"]\n\turl = ${remote}\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n[branch "${branch}"]\n\tremote = origin\n\tmerge = refs/heads/${branch}\n` : ""}`;
    plant(files, `${path}/.git`, withMeta({ owner, at, mode }, {
        HEAD: `ref: refs/heads/${branch}\n`, config, index: 1184, refs: { heads: { [branch]: commit }, ...(remote && { remotes: { origin: { [branch]: commit } } }) },
        ...(fetched && { FETCH_HEAD: withMeta({ at: fetched }, `${commit.trim()}\t\tbranch '${branch}' of ${remote}\n`) }),
    }));
}

export interface GitDir {
    /** Of the working tree. */
    path: string;
    mode: number;
    owner: string;
    changed: number;
    fetched?: number;
    branch: string;
    commit: string;
    upstream?: string;
    inSync?: boolean;
    remotes: { name: string; url: string; credential: boolean }[];
}

/** The repositories as the files of the host say them now. */
export function repositoriesOf({ files }: Host): GitDir[] {
    const text = (path: string) => {
        const file = files.find(path);
        return file?.kind === "file" ? textOf(file).trim() : "";
    };
    const heads = ["/etc", "/home", "/opt", "/root", "/srv", "/var/www"].flatMap((root) => (files.find(root) ? [...files.walk(root)] : [])).filter((f): f is [string, File] => f[0].endsWith("/.git/HEAD") && f[1].kind === "file");
    return heads.map(([head]) => {
        const git = head.slice(0, -5);
        const branch = text(head).split("refs/heads/")[1] ?? "";
        const commit = text(`${git}/refs/heads/${branch}`);
        const remotes = [...text(`${git}/config`).matchAll(/\[remote "(\S+)"\]\s+url = (\S+)/g)].map(([, name = "", url = ""]) => ({ name, url: url.replace(/\/\/[^/@]+@/, "//"), credential: /\/\/[^/@]*:[^/@]+@/.test(url) }));
        const theirs = text(`${git}/refs/remotes/origin/${branch}`);
        const { mode, owner } = files.dir(git);
        return { path: git.slice(0, -5), mode, owner, changed: files.get(`${git}/index`).mtime, fetched: files.find(`${git}/FETCH_HEAD`)?.mtime, branch, commit, remotes, ...(theirs && { upstream: `origin/${branch}`, inSync: theirs === commit }) };
    });
}
