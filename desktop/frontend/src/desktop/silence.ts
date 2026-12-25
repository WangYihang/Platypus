/** The server sends a text message every 5 seconds while the agent answers (tellAlive in internal/api/handler_desktops.go). */
const SILENT_AFTER = 12_000;

/** Tells when nothing has arrived for a while, and when something does again: not of an
 *  older server, which sends no text messages. They go no further, as noVNC would take
 *  them for a picture. */
export function watchSilence(socket: WebSocket, tell: (silent: boolean) => void) {
    let heard: number | undefined;
    let silent = false;
    const now = (is: boolean) => {
        if (is !== silent) tell((silent = is));
    };
    socket.addEventListener("message", (e) => {
        const text = typeof e.data === "string";
        if (text || heard) heard = Date.now();
        now(false);
        if (text) e.stopImmediatePropagation();
    });
    const check = setInterval(() => now(heard !== undefined && Date.now() - heard > SILENT_AFTER), 1000);
    socket.addEventListener("close", () => clearInterval(check));
}
