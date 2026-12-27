// How long the web UI waits for the server. A line that went silent gives no
// error, so without a limit a page would wait for ever.

import { t } from "@/i18n";

/** In milliseconds. The server gives up a little before the longer ones, and its
 *  answer says more. */
export const WAIT = {
    /** Whether the server is there. */
    ping: 5_000,
    normal: 30_000,
    /** A host works on it, up to 2 minutes and 10 seconds. */
    host: 150_000,
    /** What a host has 5 minutes for: an install, a check of all files. */
    long: 330_000,
    /** Uploads, downloads and streams. */
    none: Infinity,
} as const;

export interface RequestOptions extends RequestInit {
    /** The longest wait for the answer to begin, and again for the rest of it where it is
     *  read here. WAIT.normal without it, and WAIT.none for a file that is sent. */
    waitMs?: number;
}

/** No answer came in time. What was asked for may have been done: nothing here
 *  asks for it again. */
export class NoAnswerError extends Error {
    constructor(changes: boolean) {
        super(t(changes ? "common:error.timeout" : "common:error.noAnswer"));
        this.name = "NoAnswerError";
    }
}

const isFile = (body: RequestInit["body"]) => !!body && typeof body !== "string";

/** fetch with the limit. `read` takes the answer; its reading has the limit too. */
export async function fetchWithin<T>(
    url: string,
    { waitMs, signal, ...init }: RequestOptions,
    read: (r: Response) => T | Promise<T>,
): Promise<T> {
    const limit = waitMs ?? (isFile(init.body) ? WAIT.none : WAIT.normal);
    if (limit === WAIT.none) return read(await fetch(url, { ...init, signal }));
    const stop = new AbortController();
    // Stays after the answer: the caller may still be reading it.
    const forward = () => stop.abort(signal!.reason);
    if (signal?.aborted) forward();
    signal?.addEventListener("abort", forward, { once: true });
    const late = () => stop.abort(new NoAnswerError((init.method ?? "GET") !== "GET"));
    let timer = setTimeout(late, limit);
    try {
        const r = await fetch(url, { ...init, signal: stop.signal });
        clearTimeout(timer);
        timer = setTimeout(late, limit);
        return await read(r);
    } finally {
        clearTimeout(timer);
    }
}
