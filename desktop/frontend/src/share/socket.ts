import { ApiError } from "@/lib/apiError";
import { authFetch, getSession } from "@/lib/auth";
import { foreignPage } from "@/lib/liveConnections";
import { wait, waitFor } from "@/lib/retryWait";
import { t } from "@/i18n";

// The WebSockets of internal/api/handler_share.go, open until the server says
// that it is over.

const OVER = 4010;
const ACCESS_OVER = 4004;
const NORMAL = 1000;
/** A reason of this file: the server's are words for other ends too. */
export const NO_ACCESS = "no_access";
/** The page read too slowly, and may come back. */
const BEHIND = "behind";

export type Ended = { reason: string } | { error: unknown };

interface Events {
    /** A connection is open; send works until onAway. */
    onOpen?: (send: (data: string | Uint8Array<ArrayBuffer>) => void) => void;
    onAway?: () => void;
    onMessage: (data: string | Uint8Array) => void;
    onEnd: (why: Ended) => void;
}

/** Connects to path, and again each time the connection breaks. Returns what ends it. */
export function stayConnected(path: string, on: Events): () => void {
    const stop = new AbortController();
    void run(path, on, stop.signal).then(
        (why) => stop.signal.aborted || on.onEnd(why),
        (error: unknown) => stop.signal.aborted || on.onEnd({ error }),
    );
    return () => stop.abort(new Error("closed")); // i18n-ignore: nobody reads it
}

async function run(path: string, on: Events, signal: AbortSignal): Promise<Ended> {
    for (let failures = 1; ; failures++) {
        const { opened, code, reason } = await once(path, on, signal);
        signal.throwIfAborted();
        if (code === ACCESS_OVER) return { reason: NO_ACCESS };
        if (code === OVER && reason !== BEHIND) return { reason };
        if (opened) failures = 1;
        else await whyNot(path);
        await wait(waitFor(failures), signal);
    }
}

function once(path: string, on: Events, signal: AbortSignal): Promise<{ opened: boolean; code: number; reason: string }> {
    const session = getSession();
    if (!session) throw new Error(t("common:error.notConnected"));
    // A browser cannot send the token in a header here: see platform/App.web.ts.
    const ws = new WebSocket(session.serverURL.replace(/^http/, "ws") + path, ["tty", "Bearer." + session.sessionToken]);
    ws.binaryType = "arraybuffer";
    let opened = false;
    ws.addEventListener("open", () => {
        if (signal.aborted) return ws.close(NORMAL);
        opened = true;
        on.onOpen?.((data) => ws.readyState === WebSocket.OPEN && ws.send(data));
    });
    ws.addEventListener("message", ({ data }: MessageEvent<string | ArrayBuffer>) => {
        if (!signal.aborted) on.onMessage(typeof data === "string" ? data : new Uint8Array(data));
    });
    // Browsers warn in the console when a socket is closed before it is open.
    const close = () => ws.readyState !== WebSocket.CONNECTING && ws.close(NORMAL);
    signal.addEventListener("abort", close);
    return new Promise((resolve) =>
        ws.addEventListener("close", ({ code, reason }) => {
            signal.removeEventListener("abort", close);
            if (opened && !signal.aborted) on.onAway?.();
            resolve({ opened, code, reason });
        }),
    );
}

/** A browser does not say why there was no WebSocket. The same request without
 *  one does: it throws if another try is of no use. */
async function whyNot(path: string): Promise<void> {
    try {
        await authFetch(path);
    } catch (e) {
        if (!(e instanceof ApiError)) {
            if (e instanceof TypeError) return; // no connection
            throw e;
        }
        if (e.status === 400) {
            const foreign = foreignPage(getSession()?.serverURL ?? window.location.origin);
            if (foreign) throw new Error(foreign, { cause: e });
        } else if (e.status < 500 && e.status !== 429) throw e;
    }
}
