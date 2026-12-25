// Downloads a file into memory, over one connection after the other: a server that is
// restarted, or a host that is away for a moment, does not end it.

import { ApiError } from "./apiError";
import { authFetchOn } from "./auth";
import { mayPass } from "./mayPass";
import { wait, waitFor } from "./retryWait";

/** Failures in a row, some eight minutes, after which a download gives up. */
export const DOWNLOAD_TRIES = 20;
// So much is given to the browser at a time, which keeps a large blob on disk.
const PIECE = 16 << 20;

/** Bytes as they come. */
class Pieces {
    size = 0;
    readonly #kept: Blob[] = [];
    #last: Uint8Array<ArrayBuffer>[] = [];
    #lastSize = 0;

    async take(body: ReadableStream<Uint8Array<ArrayBuffer>>): Promise<void> {
        const reader = body.getReader();
        for (let next = await reader.read(); !next.done; next = await reader.read()) {
            this.#last.push(next.value);
            this.size += next.value.byteLength;
            this.#lastSize += next.value.byteLength;
            if (this.#lastSize >= PIECE) this.#keep();
        }
    }

    #keep() {
        this.#kept.push(new Blob(this.#last));
        this.#last = [];
        this.#lastSize = 0;
    }

    blob(): Blob {
        this.#keep();
        return new Blob(this.#kept);
    }
}

// So often it begins anew because the file changed.
const RESTARTS = 3;

/**
 * The file that url reads whole. After a broken connection it goes on with the
 * byte it has not got, or begins anew if the file has changed since; the server
 * refuses both once the download was canceled. onWait hears when it waits for that, and when it goes on.
 */
export async function fileBlob(serverId: string, url: string, onWait: (waits: boolean) => void): Promise<Blob> {
    for (let restarts = 0; ; restarts++) {
        try {
            return await oneVersion(serverId, url, onWait);
        } catch (e) {
            if (restarts >= RESTARTS || !(e instanceof ApiError) || e.code !== "changed_meanwhile") throw e;
        }
    }
}

async function oneVersion(serverId: string, url: string, onWait: (waits: boolean) => void): Promise<Blob> {
    const got = new Pieces();
    let id = ""; // of the transfer
    let total = -1;
    for (let tries = 0; ; ) {
        const before = got.size;
        try {
            const headers: HeadersInit = id ? { "X-Transfer-Id": id, Range: `bytes=${got.size}-` } : {};
            const r = await authFetchOn(serverId, url, { headers });
            if (id) {
                onWait(false);
            } else {
                id = r.headers.get("X-Transfer-Id") ?? "";
                total = Number(r.headers.get("Content-Length") ?? -1);
            }
            if (r.body) await got.take(r.body);
            return got.blob();
        } catch (e) {
            // Only the end may have been lost.
            if (got.size === total) return got.blob();
            tries = got.size > before ? 1 : tries + 1;
            if (!id || tries > DOWNLOAD_TRIES || !mayPass(e, tries)) {
                onWait(false);
                throw e;
            }
        }
        onWait(true);
        await wait(waitFor(tries));
    }
}
