import { wait } from "./retryWait";

// How a connection of a page comes back after it was lost: of a terminal, and of a desktop.

const RETRY_MS = [1_000, 2_000, 5_000, 10_000];
const UNTIL_SHOWN = 2 ** 31 - 1;

/** Whether a WebSocket closed with this code because its connection broke, or something between here
 *  and the server closed it. */
export const isBroken = (code: number) => [1001, 1005, 1006].includes(code);

/** The wait after so many failures in a row, from 0 on. It ends early when the browser is online
 *  again or the page is shown. Nobody looks at a page that is hidden: it waits until then. */
export const waitToComeBack = (failures: number, signal: AbortSignal) =>
    wait(document.visibilityState === "hidden" ? UNTIL_SHOWN : RETRY_MS[Math.min(failures, RETRY_MS.length - 1)]!, signal);

/** Calls look when the page is seen again or the network is back. A phone cuts the connections of
 *  a page in the background and does not tell it. Returns what ends that. */
export function onSeenAgain(look: () => void): () => void {
    const seen = () => document.visibilityState === "hidden" || look();
    const events: [EventTarget, string][] = [[document, "visibilitychange"], [window, "online"], [window, "pageshow"]];
    for (const [target, name] of events) target.addEventListener(name, seen);
    return () => {
        for (const [target, name] of events) target.removeEventListener(name, seen);
    };
}

/** Ends a connection that is dead: its close would only be noticed after minutes. */
export function dropDead(ws: WebSocket): void {
    ws.dispatchEvent(new CloseEvent("close", { code: 1006 }));
    ws.close();
}
