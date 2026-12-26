import { createHash } from "node:crypto";
import { type FileHandle, open } from "node:fs/promises";
import { basename } from "node:path";

import type { Operations } from "./api/operations.gen.ts";
import type { UploadStatus } from "./api/types.gen.ts";
import { clock } from "./clock.ts";
import { passes, pause, TRIES } from "./copying.ts";
import type { CopyOptions } from "./download.ts";
import { notPlatypus, PlatypusError } from "./errors.ts";

export async function upload(api: Operations, [project, agent]: [string, string], local: string, remote: string, { replace = false }: CopyOptions) {
    const file = await open(local);
    try {
        const before = await file.stat({ bigint: true });
        if (!before.isFile()) throw new PlatypusError(`${local} is not a file`);
        const size = Number(before.size);
        const started = await api.fsUploadStart(project, agent, { file_name: basename(local), path: remote, size, replace });
        const up = new Upload(api, [project, agent, started.transfer_id], started.part_size ?? 0, size, replace);
        try {
            await up.send(file);
            const now = await file.stat({ bigint: true });
            if (now.size !== before.size || now.mtimeNs !== before.mtimeNs) throw new PlatypusError(`${local} changed while it was copied`);
            await up.finish();
        } catch (e) {
            // The host deletes what it has. If that fails too, it does so by itself later.
            await api.cancelTransfer(project, started.transfer_id).catch(() => {});
            throw e;
        }
    } finally {
        await file.close();
    }
}

const sha256 = (...parts: Uint8Array[]) => parts.reduce((hash, part) => hash.update(part), createHash("sha256")).digest();

/** One upload in parts. */
class Upload {
    readonly #api: Operations;
    readonly #where: [project: string, agent: string, id: string];
    readonly #partSize: number;
    readonly #size: number;
    readonly #replace: boolean;
    #at = 0; // what the host has
    #chain: Uint8Array = new Uint8Array(32); // the checksum of that (fsUploadStart says how)

    constructor(api: Operations, where: [string, string, string], partSize: number, size: number, replace: boolean) {
        if (partSize <= 0) throw notPlatypus("no part size");
        this.#api = api;
        this.#where = where;
        this.#partSize = partSize;
        this.#size = size;
        this.#replace = replace;
    }

    async send(file: FileHandle): Promise<void> {
        while (this.#at < this.#size) {
            const part = Buffer.alloc(Math.min(this.#partSize, this.#size - this.#at));
            for (let n = 0; n < part.length; ) {
                const { bytesRead } = await file.read(part, n, part.length - n, this.#at + n);
                if (bytesRead === 0) throw new PlatypusError("the file changed while it was copied");
                n += bytesRead;
            }
            await this.#sendPart(part);
        }
    }

    async #sendPart(part: Uint8Array): Promise<void> {
        const digest = sha256(part), after = this.#at + part.length, chain = sha256(this.#chain, digest);
        const query = { "Content-Digest": `sha-256=:${digest.toString("base64")}:` };
        const st = await this.#persist(
            () => this.#api.fsUploadPart(...this.#where, this.#at, Buffer.from(this.#chain).toString("hex"), part, query),
            (st) => st.received !== this.#at,
        );
        if (st.received !== after || st.chain?.toLowerCase() !== chain.toString("hex")) throw new PlatypusError("the host has other bytes than were sent");
        this.#at = after;
        this.#chain = chain;
    }

    /** Has the host check the file and give it its name, and waits for that. */
    async finish(): Promise<void> {
        let st = await this.#persist(
            () => this.#api.fsUploadFinish(...this.#where, { replace: this.#replace }),
            (st) => st.status !== "running" || st.state !== "open",
        );
        for (let wait = 0.1; st.status !== "done"; wait = Math.min(2 * wait, 2)) {
            if (st.status !== "running" || st.state === "open") throw new PlatypusError(`the host did not take it: ${st.error}`);
            if (st.state === "target_changed") throw new PlatypusError("the file on the host changed meanwhile");
            await clock.sleep(wait);
            st = await this.#persist(() => this.#status(), () => true);
        }
    }

    #status(): Promise<UploadStatus> {
        return this.#api.fsUploadStatus(...this.#where);
    }

    /**
     * Does a step. After a failure that passes it asks where the upload is, and
     * does the step again unless that says that it is done.
     */
    async #persist(step: () => Promise<UploadStatus>, done: (st: UploadStatus) => boolean): Promise<UploadStatus> {
        for (let tries = 0; ; tries++) {
            try {
                if (tries > 0) {
                    const now = await this.#status();
                    if (done(now)) return now;
                }
                return await step();
            } catch (e) {
                if (!passes(e, tries + 1) || tries >= TRIES) throw e;
                await pause(tries);
            }
        }
    }
}
