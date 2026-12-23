import { useEffect, useRef } from "react";
import { Terminal as Xterm, type ITheme } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";

import {
    CloseTerminal,
    OpenTerminal,
    ResizeTerminal,
    SendTerminalInput,
} from "@/platform/App.web";
import { EventsOff, EventsOn } from "@/platform/runtime.web";
import { font, palette } from "../layout/theme";
import { loadFont } from "@/lib/fonts";
import { cssValue } from "@/lib/cssValue";
import { readPreference } from "../lib/preferences";
import { terminalClosedMessage } from "../lib/terminalClose";
import { useTerminals } from "../terminal/terminals";
import { useTransfers } from "../terminal/useTransfers";

interface Props {
    projectID: string;
    sessionHash: string;
    // The shell's id in terminal/terminals, for its one-shot initial
    // command (e.g. `cd /etc\n`).
    shellId: string;
    // Goes up when this terminal should take the keyboard; 0 while it is
    // not the one shown.
    focus: number;
    // shell is the shell to start ("" or omitted = the server's per-OS
    // default, see lib/terminalShells).
    shell?: string;
    // onShellStarted gets the shell the server reports it started.
    onShellStarted?: (shell: string) => void;
    // onClose gets the close reason (e.g. "shell_failed: …").
    onClose?: (reason?: string) => void;
}

// xtermTheme reads the design tokens; xterm paints on a canvas and needs
// their values. The background is the page's, so the terminal blends in.
function xtermTheme(): ITheme {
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

// Minimum cols/rows we ever forward to the agent. xterm-fit reads
// `clientWidth` / `clientHeight` of the host element and divides by
// the rendered char dimensions; while the terminal dock animates
// open (or while a parent panel resizes) the host is briefly very
// small, so fit() returns absurd dimensions like 9 cols × 7 rows.
// Sending those over the wire makes the agent's PTY actually resize
// to 9×7, which both wraps the live shell weirdly AND gets baked
// into the recorded .cast — playback then jumps to "huge text" mid-
// stream when the recording replays the bogus resize. The real
// dims always settle to something sensible once layout finishes,
// so we just suppress sub-threshold transients and let the next
// ResizeObserver fire deliver the steady-state value.
//
// 40 × 10 is well below the DEC VT100 24-row historical minimum but
// far above any layout glitch we've seen in the wild (9×7 was the
// reported case). Picking the floor too low lets the player still
// render "huge" text during the transient; too high and we'd lie
// to the agent about a genuinely-small operator terminal. 40×10
// keeps replay readable without inflating any realistic geometry.
const MIN_TERM_COLS = 40;
const MIN_TERM_ROWS = 10;

// One <Terminal> per open session tab. Owns the xterm instance and the
// underlying termID returned from OpenTerminal; reroutes Wails events to
// xterm.write() and xterm.onData → SendTerminalInput.
export default function Terminal({ projectID, sessionHash, shellId, focus, shell = "", onShellStarted, onClose }: Props) {
    const containerRef = useRef<HTMLDivElement | null>(null);
    const xtermRef = useRef<Xterm | null>(null);
    const fitRef = useRef<FitAddon | null>(null);
    const termIDRef = useRef<string>("");
    // onClose is forwarded through a ref so re-renders that only change the
    // callback identity (e.g. parent state updates) don't re-run the xterm
    // setup effect and tear down the WebSocket.
    const onCloseRef = useRef(onClose);
    useEffect(() => {
        onCloseRef.current = onClose;
    }, [onClose]);
    const onShellStartedRef = useRef(onShellStarted);
    useEffect(() => {
        onShellStartedRef.current = onShellStarted;
    }, [onShellStarted]);
    const { panel, onMessage: onTransfer, stop: stopTransfer } = useTransfers(() => xtermRef.current?.focus());

    useEffect(() => {
        if (!containerRef.current) return;

        // Pull terminal-shaped prefs from localStorage at construction
        // time so user changes in Settings → Terminal are reflected on
        // the next opened shell (re-mount of this component).
        const fontSize = readPreference("terminal.fontSize");
        const cursorBlink = readPreference("terminal.cursorBlink");
        const scrollback = readPreference("terminal.scrollback");

        const xterm = new Xterm({
            fontFamily: cssValue(font.mono),
            fontSize,
            lineHeight: 1.2,
            theme: xtermTheme(),
            cursorBlink,
            scrollback,
            allowProposedApi: true,
        });
        const fit = new FitAddon();
        xterm.loadAddon(fit);
        xterm.open(containerRef.current);
        fit.fit();
        let tellSize = () => {};

        xtermRef.current = xterm;
        fitRef.current = fit;

        let cancelled = false;
        let cleanupFns: Array<() => void> = [];

        // xterm keeps the size of a cell until its font is set to another.
        void loadFont("Geist Mono").then((loaded) => {
            if (cancelled || !loaded) return;
            xterm.options.fontFamily = "monospace";
            xterm.options.fontFamily = cssValue(font.mono);
            // A hidden one fits when it shows.
            if (!containerRef.current?.clientWidth) return;
            fit.fit();
            tellSize();
        });

        OpenTerminal(projectID, sessionHash, shell)
            .then((id: string) => {
                if (cancelled) {
                    void CloseTerminal(id);
                    return;
                }
                termIDRef.current = id;

                const encoder = new TextEncoder();
                // void, not await or .catch: these are per-keystroke
                // RPCs to the Go side. There is no useful place to put
                // a failure — you cannot toast on every character —
                // and a dead link makes itself obvious immediately, by
                // the terminal no longer echoing.
                xterm.onData((data) => {
                    void SendTerminalInput(id, Array.from(encoder.encode(data)));
                });

                // The xterm viewport must track the container element, not
                // just the window: the terminal is hosted in a drag-resizable
                // dock (TerminalDock) and in tabs whose layout can change
                // without firing window.resize. A ResizeObserver on the host
                // element catches every case; window resizes come along for
                // free because they also resize the container.
                let lastCols = xterm.cols;
                let lastRows = xterm.rows;
                let rafHandle: number | null = null;
                const applyResize = () => {
                    rafHandle = null;
                    // A hidden terminal (another tab active, the dock
                    // collapsed) has no layout, but FitAddon still reads a
                    // width from the computed style ("100%" → 100px) and
                    // shrinks xterm to ~10 columns, which reflows and cuts
                    // the visible lines (the prompt read "root@deb" once
                    // the tab showed again). Fit only a laid-out terminal.
                    const el = containerRef.current;
                    if (!el || el.clientWidth === 0 || el.clientHeight === 0) return;
                    try {
                        fit.fit();
                    } catch {
                        // Container has no layout yet (0×0); the observer
                        // will fire again once it does.
                        return;
                    }
                    if (xterm.cols === lastCols && xterm.rows === lastRows) {
                        return;
                    }
                    // Drop transient layout glitches (dock animating
                    // open, parent panel resizing). See MIN_TERM_*
                    // comment above. Don't update lastCols/lastRows
                    // either — the next observer fire will compare
                    // against the previously valid steady-state value.
                    if (xterm.cols < MIN_TERM_COLS || xterm.rows < MIN_TERM_ROWS) {
                        return;
                    }
                    lastCols = xterm.cols;
                    lastRows = xterm.rows;
                    void ResizeTerminal(id, xterm.cols, xterm.rows);
                };
                const scheduleResize = () => {
                    if (rafHandle !== null) return;
                    rafHandle = requestAnimationFrame(applyResize);
                };
                const ro = new ResizeObserver(scheduleResize);
                if (containerRef.current) {
                    ro.observe(containerRef.current);
                }
                cleanupFns.push(() => {
                    ro.disconnect();
                    if (rafHandle !== null) {
                        cancelAnimationFrame(rafHandle);
                    }
                });

                EventsOn(`terminal:output:${id}`, (b64: string) => {
                    try {
                        // Decode base64 → Uint8Array and hand the raw bytes
                        // to xterm. atob() returns a Latin-1 string where
                        // every byte becomes one codepoint, which mangles
                        // UTF-8 multi-byte sequences (CJK, emoji, line
                        // box-drawing) into mojibake. xterm.write accepts
                        // Uint8Array and runs its own UTF-8 decoder.
                        const binary = atob(b64);
                        const bytes = new Uint8Array(binary.length);
                        for (let i = 0; i < binary.length; i++) {
                            bytes[i] = binary.charCodeAt(i);
                        }
                        xterm.write(bytes);
                    } catch (e) {
                        xterm.write(`\r\n[decode err: ${String(e)}]\r\n`);
                    }
                });
                EventsOn(`terminal:shell:${id}`, (started: string) => {
                    onShellStartedRef.current?.(started);
                });
                EventsOn(`terminal:transfer:${id}`, onTransfer);
                EventsOn(`terminal:closed:${id}`, (reason?: string) => {
                    stopTransfer();
                    xterm.write(terminalClosedMessage(reason));
                    onCloseRef.current?.(reason);
                });
                cleanupFns.push(() => {
                    EventsOff(`terminal:output:${id}`);
                    EventsOff(`terminal:shell:${id}`);
                    EventsOff(`terminal:transfer:${id}`);
                    EventsOff(`terminal:closed:${id}`);
                });

                // Trigger initial size sync now that the terminal is
                // open. The server's WS handler blocks reading the
                // first frame as a resize, so we MUST send something.
                // If layout hasn't settled yet (e.g. the dock is
                // mid-animation when OpenTerminal resolves) we still
                // forward at least MIN_TERM_* — better than a 9×7
                // PTY; the next ResizeObserver fire delivers the
                // steady-state size.
                tellSize = () => {
                    [lastCols, lastRows] = [xterm.cols, xterm.rows];
                    void ResizeTerminal(
                        id,
                        Math.max(xterm.cols, MIN_TERM_COLS),
                        Math.max(xterm.rows, MIN_TERM_ROWS),
                    );
                };
                tellSize();

                // Type the shell's one-shot command. The "Open in terminal here"
                // action in the file browser sets this to a
                // `cd /some/path\n` so the operator lands directly
                // in the directory they were just browsing instead
                // of having to retype the cd by hand.
                const cmd = useTerminals.getState().takeInitialCommand(shellId);
                if (cmd) void SendTerminalInput(id, Array.from(encoder.encode(cmd)));
            })
            .catch((err: unknown) => {
                xterm.write(`\r\n[failed to open: ${String(err)}]\r\n`);
            });

        return () => {
            cancelled = true;
            cleanupFns.forEach((fn) => fn());
            const id = termIDRef.current;
            if (id) {
                CloseTerminal(id).catch(() => {});
            }
            xterm.dispose();
        };
    }, [projectID, sessionHash, shellId, shell, onTransfer, stopTransfer]);

    // After the setup above, so a new terminal takes the keyboard too.
    useEffect(() => {
        if (focus > 0) xtermRef.current?.focus();
    }, [focus]);

    return (
        <div className="relative size-full">
            <div
                ref={containerRef}
                style={{ height: "100%", width: "100%", background: palette.main }}
            />
            {panel}
        </div>
    );
}
