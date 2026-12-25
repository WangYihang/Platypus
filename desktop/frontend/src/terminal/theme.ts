import type { ITheme } from "@xterm/xterm";

import { palette } from "@/layout/theme";
import { cssValue } from "@/lib/cssValue";

// xtermTheme reads the design tokens; xterm paints on a canvas and needs
// their values. The background is the page's, so the terminal blends in.
export function xtermTheme(): ITheme {
    const c = {
        black: cssValue(palette.rail),
        red: cssValue("var(--color-ansi-red)"),
        green: cssValue(palette.success),
        yellow: cssValue("var(--color-ansi-yellow)"),
        blue: cssValue("var(--color-ansi-blue)"),
        magenta: cssValue("var(--color-ansi-magenta)"),
        cyan: cssValue("var(--color-ansi-cyan)"),
        white: cssValue(palette.textPrimary),
    };
    return {
        background: cssValue(palette.main),
        foreground: c.white,
        cursor: c.white,
        cursorAccent: cssValue(palette.main),
        selectionBackground: cssValue(palette.borderStrong),
        ...c,
        brightBlack: cssValue(palette.textMuted),
        brightRed: c.red,
        brightGreen: c.green,
        brightYellow: c.yellow,
        brightBlue: c.blue,
        brightMagenta: c.magenta,
        brightCyan: c.cyan,
        brightWhite: c.white,
    };
}
