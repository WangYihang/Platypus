// Downloads a file into memory, over one connection after the other: a server that is
// restarted, or a host that is away for a moment, does not end it.

import { WAIT } from "./answer";
import { ApiError } from "./apiError";
import { authFetchOn } from "./auth";
import { mayPass } from "./mayPass";
import { waitFor } from "./retryWait";
import { type Sender, endDownload, startDownload, waitsFor } from "./upload-senders";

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

/** One version of a file, over several requests. */
class Version {
    readonly got = new Pieces();
    /** Set once there is a transfer that can go on. */
    shown: Sender | undefined;
    #id = "";
    #total = -1;

    constructor(readonly serverId: string, readonly url: string, readonly onWait: (waits: boolean) => void) {}

    /** Whether all of it came, though the end of the answer may have been lost. */
    get whole(): boolean {
        return this.got.size === this.#total;
    }

    /** Asks for the bytes that are missing, and takes them. */
    async ask(): Promise<void> {
        const headers: HeadersInit = this.shown ? { "X-Transfer-Id": this.#id, Range: `bytes=${this.got.size}-` } : {};
        const r = await authFetchOn(this.serverId, this.url, { headers, waitMs: WAIT.none });
        if (this.shown) {
            this.onWait(false);
            this.shown.show("sending");
        } else {
            this.#id = r.headers.get("X-Transfer-Id") ?? "";
            this.#total = Number(r.headers.get("Content-Length") ?? -1);
            if (this.#id) this.shown = startDownload(this.#id);
        }
        if (r.body) await this.got.take(r.body);
    }

    end() {
        if (this.shown) endDownload(this.#id);
    }
}

async function oneVersion(serverId: string, url: string, onWait: (waits: boolean) => void): Promise<Blob> {
    const v = new Version(serverId, url, onWait);
    try {
        for (let tries = 0; ; ) {
            const before = v.got.size;
            try {
                await v.ask();
                return v.got.blob();
            } catch (e) {
                if (v.whole) return v.got.blob();
                tries = v.got.size > before ? 1 : tries + 1;
                if (!v.shown || tries > DOWNLOAD_TRIES || !mayPass(e, tries)) throw e;
                v.shown.show(waitsFor(e));
            }
            onWait(true);
            await v.shown.sleep(waitFor(tries));
        }
    } catch (e) {
        onWait(false);
        throw e;
    } finally {
        v.end();
    }
}
