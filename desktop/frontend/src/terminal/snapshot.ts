import { SerializeAddon } from "@xterm/addon-serialize";
import type { Terminal } from "@xterm/xterm";

/** What the server takes (maxScreen in internal/api/terminal_share.go). */
const MAX_BYTES = 256 * 1024;

/** The sequences that draw what the terminal shows after all output that it has got so
 *  far, for a guest. What scrolled out of it is not for others. */
export function screenOf(term: Terminal): Promise<string> {
    return new Promise((resolve) =>
        term.write("", () => {
            const addon = new SerializeAddon();
            term.loadAddon(addon);
            const screen = addon.serialize({ scrollback: 0 });
            addon.dispose();
            resolve(new Blob([screen]).size > MAX_BYTES ? "" : screen);
        }),
    );
}
