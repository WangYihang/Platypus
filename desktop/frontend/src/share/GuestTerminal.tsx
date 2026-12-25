import { Terminal as Xterm } from "@xterm/xterm";
import { type RefObject, useEffect, useRef } from "react";
import "@xterm/xterm/css/xterm.css";

import { font } from "@/layout/theme";
import { cssValue } from "@/lib/cssValue";
import { loadFont } from "@/lib/fonts";
import { readPreference } from "@/lib/preferences";
import { touchScroll } from "@/lib/touchScroll";
import { xtermTheme } from "@/terminal/theme";

import { isFocusReport, keepQuiet } from "./quiet";
import type { Screen } from "./useGuest";

/** Smaller cannot be read: then it scrolls. */
const SMALLEST_FONT = 8;

interface Props {
    screenRef: RefObject<Screen | null>;
    mayType: boolean;
    onType: (text: string) => void;
    /** The owner sees lines that never came here. */
    onMissing: () => void;
}

/** The terminal of somebody else, in the size of theirs. */
export default function GuestTerminal({ screenRef, mayType, onType, onMissing }: Props) {
    const around = useRef<HTMLDivElement>(null);
    const inside = useRef<HTMLDivElement>(null);
    const term = useRef<Xterm>(null);
    const tell = useRef({ onType, onMissing });
    useEffect(() => {
        tell.current = { onType, onMissing };
    }, [onType, onMissing]);

    useEffect(() => {
        const box = around.current!;
        const largest = readPreference("terminal.fontSize");
        const xterm = new Xterm({
            fontFamily: cssValue(font.mono),
            fontSize: largest,
            lineHeight: 1.2,
            theme: xtermTheme(),
            cursorBlink: readPreference("terminal.cursorBlink"),
            scrollback: readPreference("terminal.scrollback"),
            disableStdin: true,
            allowProposedApi: true,
        });
        keepQuiet(xterm);
        xterm.open(inside.current!);
        xterm.onData((data) => isFocusReport(data) || tell.current.onType(data));
        const fit = () => {
            if (box.clientWidth === 0) return;
            xterm.options.fontSize = largest;
            const drawn = inside.current!.querySelector<HTMLElement>(".xterm-screen")!;
            // The width of a letter grows in steps, so this is only near.
            const near = Math.min(1, box.clientWidth / drawn.offsetWidth, box.clientHeight / drawn.offsetHeight);
            let size = Math.floor(largest * near);
            xterm.options.fontSize = Math.max(SMALLEST_FONT, size);
            while (size > SMALLEST_FONT && (drawn.offsetWidth > box.clientWidth || drawn.offsetHeight > box.clientHeight)) xterm.options.fontSize = --size;
            inside.current!.style.width = `${drawn.offsetWidth}px`;
            inside.current!.style.height = `${drawn.offsetHeight}px`;
        };
        const watch = new ResizeObserver(fit);
        watch.observe(box);
        term.current = xterm;
        let begun = false;
        screenRef.current = {
            clear: () => {
                begun = false;
                xterm.reset();
            },
            // After the output before it, which was for the other size.
            size: ({ columns, rows }) => {
                const had = begun;
                xterm.write("", () => {
                    // A window that grows shows again what scrolled out of it.
                    if (had && rows - xterm.rows > xterm.buffer.normal.baseY) tell.current.onMissing();
                    xterm.resize(columns, rows);
                    fit();
                });
            },
            output: (data) => {
                begun = true;
                xterm.write(data);
            },
        };
        let gone = false;
        // xterm keeps the size of a cell until its font is set to another.
        void loadFont("Geist Mono").then((loaded) => {
            if (gone || !loaded) return;
            xterm.options.fontFamily = "monospace";
            xterm.options.fontFamily = cssValue(font.mono);
            fit();
        });
        const untouch = touchScroll(xterm, inside.current!, box);
        return () => {
            gone = true;
            screenRef.current = null;
            untouch();
            watch.disconnect();
            xterm.dispose();
        };
    }, [screenRef]);

    useEffect(() => {
        const xterm = term.current!;
        xterm.options.disableStdin = !mayType;
        // Not from a terminal of one's own, into which one types right now.
        if (mayType && !document.activeElement?.closest(".xterm")) xterm.focus();
    }, [mayType]);

    return (
        <div ref={around} className="size-full overflow-auto">
            <div ref={inside} />
        </div>
    );
}
