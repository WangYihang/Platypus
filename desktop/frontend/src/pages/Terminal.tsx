import { useCallback, useEffect, useRef, useState } from "react";
import { Terminal as Xterm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { toast } from "sonner";
import "@xterm/xterm/css/xterm.css";

import {
    AttachTerminal,
    LeaveTerminal,
    OpenTerminal,
    ResizeTerminal,
    SendTerminalInput,
    TakeTerminal,
} from "@/platform/App.web";
import { EventsOff, EventsOn } from "@/platform/runtime.web";
import { font, palette } from "../layout/theme";
import { loadFont } from "@/lib/fonts";
import { cssValue } from "@/lib/cssValue";
import { readPreference } from "../lib/preferences";
import { humanizeError } from "../lib/humanizeError";
import { terminalClosedMessage } from "../lib/terminalClose";
import { cdCommand, shellName } from "../lib/terminalShells";
import { touchScroll } from "@/lib/touchScroll";
import { keepEarlyInput } from "@/terminal/earlyInput";
import { tellPaneSize } from "@/terminal/paneSize";
import { connectKeys } from "@/terminal/touchKeys";
import { type Attach, type LinkState, useTerminals } from "../terminal/terminals";
import { xtermTheme } from "../terminal/theme";
import { useTransfers } from "../terminal/useTransfers";
import DropZone from "@/drop/DropZone";
import { findPlace } from "@/drop/place";
import { followGuests } from "@/share/owner";
import { t } from "@/i18n";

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
    // The name of the host.
    host: string;
    // The ID of the container to start it in, instead of the host itself.
    container?: string;
    // The terminal that runs already, to come back to instead of opening one.
    attach?: Attach;
    // The host cannot start a shell yet. What is typed is kept until then.
    waits?: boolean;
    // onShellStarted gets the shell the server reports it started.
    onShellStarted?: (shell: string) => void;
    // onClose gets the close reason (e.g. "shell_failed: …").
    onClose?: (reason?: string) => void;
    /** There is no terminal, and why is written into its place. */
    onNotOpened?: () => void;
}

function gate() {
    let open = () => {};
    const promise = new Promise<void>((resolve) => (open = resolve));
    return { promise, open: () => open() };
}

// One <Terminal> per open session tab. Owns the xterm instance and the
// underlying termID returned from OpenTerminal; reroutes Wails events to
// xterm.write() and xterm.onData → SendTerminalInput.
export default function Terminal({ projectID, sessionHash, shellId, focus, host, shell = "", container = "", attach, waits = false, onShellStarted, onClose, onNotOpened }: Props) {
    const containerRef = useRef<HTMLDivElement | null>(null);
    const xtermRef = useRef<Xterm | null>(null);
    const fitRef = useRef<FitAddon | null>(null);
    const termIDRef = useRef<string>("");
    // The server's ID of it.
    const openID = useRef("");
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
    const onNotOpenedRef = useRef(onNotOpened);
    useEffect(() => {
        onNotOpenedRef.current = onNotOpened;
    }, [onNotOpened]);
    const { panel, onMessage: onTransfer, stop: stopTransfer, choose: giveToTransfer } = useTransfers(() => xtermRef.current?.focus());

    const [ready] = useState(gate);
    // Where it began: a new one is in the list too, later.
    const [from] = useState(attach);
    useEffect(() => {
        if (!waits) ready.open();
    }, [waits, ready]);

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
        // It has the keyboard before there is a connection.
        const typed = keepEarlyInput();
        // A hidden terminal (another tab active, the dock collapsed) has no
        // layout, but FitAddon still reads a width from the computed style
        // ("100%" → 100px) and shrinks xterm to ~10 columns, which reflows
        // and cuts the visible lines (the prompt read "root@deb" once the
        // tab showed again). Fit only a laid-out terminal.
        const measure = () => {
            const el = containerRef.current;
            if (!el || el.clientWidth === 0 || el.clientHeight === 0) return undefined;
            fit.fit();
            return { cols: xterm.cols, rows: xterm.rows };
        };
        measure();
        // What tells the shell its size, once there is one.
        let size: ReturnType<typeof tellPaneSize> | undefined;

        xtermRef.current = xterm;
        fitRef.current = fit;

        let cancelled = false;
        let cleanupFns: Array<() => void> = [touchScroll(xterm, containerRef.current), connectKeys(shellId, xterm, typed.input)];

        // xterm keeps the size of a cell until its font is set to another.
        void loadFont("Geist Mono").then((loaded) => {
            if (cancelled || !loaded) return;
            xterm.options.fontFamily = "monospace";
            xterm.options.fontFamily = cssValue(font.mono);
            measure();
            size?.changed();
        });

        ready.promise
            .then(() => (cancelled ? "" : from ? AttachTerminal(projectID, from.id, from.take) : OpenTerminal(projectID, sessionHash, shell, container)))
            .then((id: string) => {
                if (!id) return;
                if (cancelled) {
                    void LeaveTerminal(id);
                    return;
                }
                termIDRef.current = id;

                const encoder = new TextEncoder();
                // Nothing to do about a failure: you cannot toast on every
                // character, and a dead link shows, as nothing echoes.
                const send = (data: string) => void SendTerminalInput(id, Array.from(encoder.encode(data)));

                // The xterm viewport must track the container element, not
                // just the window: the terminal is hosted in a drag-resizable
                // dock (TerminalDock) and in tabs whose layout can change
                // without firing window.resize. A ResizeObserver on the host
                // element catches every case; window resizes come along for
                // free because they also resize the container.
                let rafHandle: number | null = null;
                const applyResize = () => {
                    rafHandle = null;
                    measure();
                    size?.changed();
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
                    // v2.0.0-rc.1 does not say which shell it started.
                    typed.sendTo(send);
                });
                EventsOn(`terminal:shell:${id}`, (started: string) => {
                    onShellStartedRef.current?.(started);
                    // "Open in terminal here" of the file browser. How to quote
                    // the directory depends on the shell that started.
                    const dir = useTerminals.getState().takeInitialDir(shellId);
                    if (dir) {
                        const command = cdCommand(dir, started);
                        if (command) send(command);
                        else toast.warning(t("terminal:notTyped", { shell: shellName(started) }));
                    }
                    typed.sendTo(send);
                });
                EventsOn(`terminal:recording:${id}`, (recording: string) => useTerminals.getState().setRecording(shellId, recording));
                let unfollow: (() => void) | undefined;
                // Each time that the page comes back: another one may have had the guests.
                EventsOn(`terminal:share:${id}`, (terminal: string) => {
                    openID.current = terminal;
                    unfollow?.();
                    unfollow = followGuests(terminal, (share) => useTerminals.getState().setShare(shellId, share));
                    useTerminals.getState().setTerminal(shellId, terminal);
                });
                const gone = (link: LinkState) => {
                    stopTransfer();
                    unfollow?.();
                    useTerminals.getState().setLink(shellId, link);
                };
                EventsOn(`terminal:away:${id}`, () => gone({ state: "away" }));
                EventsOn(`terminal:elsewhere:${id}`, () => gone({ state: "elsewhere", take: () => TakeTerminal(id) }));
                EventsOn(`terminal:back:${id}`, () => useTerminals.getState().setLink(shellId, undefined));
                cleanupFns.push(() => unfollow?.());
                EventsOn(`terminal:hostUser:${id}`, (user: string) => useTerminals.getState().setHostUser(shellId, user));
                EventsOn(`terminal:transfer:${id}`, onTransfer);
                EventsOn(`terminal:closed:${id}`, (reason?: string) => {
                    stopTransfer();
                    typed.drop();
                    unfollow?.();
                    xterm.write(terminalClosedMessage(reason));
                    onCloseRef.current?.(reason);
                });
                cleanupFns.push(() => {
                    EventsOff(`terminal:output:${id}`);
                    EventsOff(`terminal:shell:${id}`);
                    EventsOff(`terminal:recording:${id}`);
                    EventsOff(`terminal:share:${id}`);
                    EventsOff(`terminal:away:${id}`);
                    EventsOff(`terminal:elsewhere:${id}`);
                    EventsOff(`terminal:back:${id}`);
                    EventsOff(`terminal:hostUser:${id}`);
                    EventsOff(`terminal:transfer:${id}`);
                    EventsOff(`terminal:closed:${id}`);
                });

                // The server waits for a size before anything else.
                size = tellPaneSize(measure, ({ cols, rows }) => void ResizeTerminal(id, cols, rows));
                cleanupFns.push(size.stop);
                // What was typed goes after the cd to its directory, not into it.
                if (!from && !useTerminals.getState().shells.find((s) => s.id === shellId)?.initialDir) typed.sendTo(send);
            })
            .catch((err: unknown) => {
                typed.drop();
                if (cancelled) return;
                xterm.write(`\r\n[${t("terminal:notOpened", { error: humanizeError(err) })}]\r\n`);
                onNotOpenedRef.current?.();
            });

        return () => {
            cancelled = true;
            cleanupFns.forEach((fn) => fn());
            const id = termIDRef.current;
            if (id) {
                void LeaveTerminal(id);
            }
            xterm.dispose();
        };
    }, [projectID, sessionHash, shellId, shell, container, from, ready, onTransfer, stopTransfer]);

    // After the setup above, so a new terminal takes the keyboard too.
    useEffect(() => {
        if (focus > 0) xtermRef.current?.focus();
    }, [focus]);

    const findDropPlace = useCallback(() => findPlace(projectID, openID.current), [projectID]);
    const back = useCallback(() => xtermRef.current?.focus(), []);

    return (
        <DropZone id={shellId} projectId={projectID} host={host} find={findDropPlace} give={giveToTransfer} onLeave={back}>
            <div
                ref={containerRef}
                style={{ height: "100%", width: "100%", background: palette.main }}
            />
            {panel}
        </DropZone>
    );
}
