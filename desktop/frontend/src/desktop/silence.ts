/** The server sends a message "alive" every 5 seconds while the agent answers (tellAlive in internal/api/handler_desktops.go). */
const SILENT_AFTER = 12_000;

/** Tells when nothing has arrived for a while, and when something does again. It begins
 *  with alive, as an older server never says that. */
export function watchSilence(tell: (silent: boolean) => void) {
    let last: number | undefined;
    let silent = false;
    const now = (is: boolean) => {
        if (is !== silent) tell((silent = is));
    };
    const check = setInterval(() => now(last !== undefined && Date.now() - last > SILENT_AFTER), 1000);
    const alive = () => {
        last = Date.now();
        now(false);
    };
    return {
        alive,
        /** Something else came. */
        heard: () => {
            if (last) alive();
        },
        /** The connection is closed. */
        stop: () => {
            clearInterval(check);
            now(false);
        },
    };
}
