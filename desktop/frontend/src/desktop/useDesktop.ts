import { type RefObject, useCallback, useEffect, useRef, useState } from "react";

import { writeText } from "@/lib/clipboard";
import { humanizeError } from "@/lib/humanizeError";

import { endText } from "./end";
import { type Desktop, type Events, type Quality, type Viewer, openVNC } from "./vnc";

type Answer = Parameters<Events["onSignIn"]>[1];

export type State =
    | { at: "idle"; message?: string }
    | { at: "connecting" }
    | { at: "signIn"; needs: string[]; answer: Answer }
    | { at: "open" };

/** useDesktop shows one desktop at a time in the element of screen. */
export function useDesktop(screen: RefObject<HTMLElement | null>, quality: Quality) {
    const viewer = useRef<Viewer | null>(null);
    const [state, setState] = useState<State>({ at: "idle" });

    const stop = useCallback(() => {
        viewer.current?.close();
        viewer.current = null;
        screen.current?.replaceChildren();
        setState({ at: "idle" });
    }, [screen]);
    // Leaving the page ends the desktop.
    const gone = useRef(false);
    useEffect(() => {
        gone.current = false;
        return () => {
            gone.current = true;
            viewer.current?.close();
            viewer.current = null;
        };
    }, []);

    // Not before the picture is there: what is hidden takes no focus.
    useEffect(() => {
        if (state.at === "open") viewer.current?.focus();
    }, [state.at]);

    async function start(desktop: Desktop) {
        if (!screen.current) return;
        setState({ at: "connecting" });
        const ended = (message: string) => {
            stop();
            setState({ at: "idle", message });
        };
        try {
            const opened = await openVNC(screen.current, desktop, quality, {
                onSignIn: (needs, answer) => setState({ at: "signIn", needs, answer }),
                onOpen: () => setState({ at: "open" }),
                onCopied: (text) => void writeText(text),
                onEnd: (reason) => ended(endText(reason)),
            });
            if (gone.current) opened.close();
            else viewer.current = opened;
        } catch (e) {
            ended(humanizeError(e));
        }
    }
    return { state, viewer, start, stop };
}
