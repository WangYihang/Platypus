import { type RefObject, useEffect, useRef, useState } from "react";

import type { Viewer } from "./viewer";

/** A text of up to so many characters goes out at once: the server slows its keys (internal/rfb/typing.go). */
const SHORT = 40;
const PORTION = 10;
/** A little slower than the server, or Cancel would come too late for what waits there. */
const MS_PER_KEY = 11;

/** useTyping sends a long text in portions, so that it can be watched and cancelled. */
export function useTyping(viewer: RefObject<Viewer | null>) {
    /** How much of a long text is through, from 0 to 1. */
    const [progress, setProgress] = useState<number>();
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

    function cancel() {
        clearTimeout(timer.current);
        setProgress(undefined);
    }
    useEffect(() => () => clearTimeout(timer.current), []);
    // The desktop, which took no keys meanwhile, has the keyboard again.
    const busy = progress !== undefined;
    useEffect(() => {
        if (!busy) viewer.current?.focus();
    }, [busy, viewer]);

    function type(text: string) {
        const chars = Array.from(text);
        const desktop = viewer.current;
        if (!desktop) return;
        if (chars.length <= SHORT) {
            desktop.type(text);
            return desktop.focus();
        }
        const next = (at: number) => {
            if (at >= chars.length || viewer.current !== desktop) return cancel();
            setProgress(at / chars.length);
            const keys = desktop.type(chars.slice(at, at + PORTION).join(""));
            timer.current = setTimeout(next, keys * MS_PER_KEY, at + PORTION);
        };
        next(0);
    }
    return { progress, busy, type, cancel };
}
