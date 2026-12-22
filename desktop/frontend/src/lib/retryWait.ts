// How long to wait for a server that does not answer.

const FIRST_WAIT_MS = 1_000;
const LONGEST_WAIT_MS = 30_000;

/** The wait after so many failures in a row, from 1 on. */
export const waitFor = (tries: number) => Math.min(FIRST_WAIT_MS * 2 ** (tries - 1), LONGEST_WAIT_MS);

/** wait ends early when the browser is online again or the page is shown. */
export function wait(ms: number, signal?: AbortSignal): Promise<void> {
    return new Promise((resolve, reject) => {
        const end = (settle: () => void) => () => {
            clearTimeout(timer);
            window.removeEventListener("online", wake);
            document.removeEventListener("visibilitychange", shown);
            signal?.removeEventListener("abort", stop);
            settle();
        };
        const wake = end(resolve);
        const shown = () => document.visibilityState === "visible" && wake();
        const stop = end(() => reject(signal!.reason as Error));
        const timer = setTimeout(wake, ms);
        window.addEventListener("online", wake);
        document.addEventListener("visibilitychange", shown);
        signal?.addEventListener("abort", stop);
        if (signal?.aborted) stop();
    });
}
