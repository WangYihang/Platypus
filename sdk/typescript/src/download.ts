import { randomBytes } from "node:crypto";
import { type FileHandle, lstat, open, realpath, rename, stat, unlink } from "node:fs/promises";

import type { Operations } from "./api/operations.gen.ts";
import type { Answer } from "./api/transport.ts";
import { passes, pause, TRIES } from "./copying.ts";
import { PlatypusError } from "./errors.ts";

export interface CopyOptions {
    /** Replace the file at the other end if there is one. */
    replace?: boolean;
}

const NEW_FILE_MODE = 0o666; // less the umask

export async function download(api: Operations, where: [string, string], remote: string, local: string, { replace = false }: CopyOptions) {
    const { path, mode } = await targetOf(local, replace);
    const part = `${path}.part-${randomBytes(4).toString("hex")}`;
    const file = await open(part, "wx", mode ?? NEW_FILE_MODE);
    try {
        try {
            await new Download(api, where, remote, file).run();
            if (mode !== undefined) await file.chmod(mode); // without the umask
        } finally {
            await file.close();
        }
        await targetOf(local, replace); // it may have appeared meanwhile
        await rename(part, path);
    } catch (e) {
        await unlink(part);
        throw e;
    }
}

/** The file to write, behind a link, and its permissions if it is there. */
async function targetOf(local: string, replace: boolean): Promise<{ path: string; mode?: number }> {
    const there = await lstat(local).catch((e: NodeJS.ErrnoException) => {
        if (e.code === "ENOENT") return undefined;
        throw e;
    });
    if (!there) return { path: local };
    if (!replace) throw Object.assign(new Error(`${local} is there already; use { replace: true }`), { code: "EEXIST", path: local });
    const path = await realpath(local), old = await stat(path);
    if (!old.isFile()) throw new PlatypusError(`${path} is not a file`);
    return { path, mode: old.mode & 0o7777 };
}

/** One download, over one connection after the other. */
class Download {
    readonly #api: Operations;
    readonly #where: [project: string, agent: string];
    readonly #remote: string;
    readonly #to: FileHandle;
    #id = ""; // of the transfer
    #at = 0; // what is written

    constructor(api: Operations, where: [string, string], remote: string, to: FileHandle) {
        this.#api = api;
        this.#where = where;
        this.#remote = remote;
        this.#to = to;
    }

    /**
     * After a broken connection it goes on where it was. That the file is still
     * the same is for the server to check.
     */
    async run(): Promise<void> {
        for (let tries = 0; ; tries++) {
            const before = this.#at;
            try {
                return await this.#next();
            } catch (e) {
                if (this.#at > before) tries = 0;
                if (!this.#id || !passes(e, tries + 1) || tries >= TRIES) throw e;
            }
            await pause(tries);
        }
    }

    /** Asks for the rest and writes it. */
    async #next(): Promise<void> {
        for await (const chunk of await this.#ask()) {
            await this.#to.appendFile(chunk);
            this.#at += chunk.length;
        }
    }

    async #ask(): Promise<Answer> {
        const goOn = this.#id ? { Range: `bytes=${this.#at}-`, "X-Transfer-Id": this.#id } : undefined;
        const answer = await this.#api.fsDownload(...this.#where, this.#remote, goOn);
        const id = answer.header("x-transfer-id") ?? "";
        if (this.#id && (id !== this.#id || answer.status !== 206)) {
            answer.close();
            throw new PlatypusError(`${this.#remote}: the connection broke, and this server is too old to go on`);
        }
        this.#id = id;
        return answer;
    }
}
