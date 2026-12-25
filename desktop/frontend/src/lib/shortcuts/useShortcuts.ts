import { useEffect, useLayoutEffect, useRef } from "react";

import { useFront } from "../front";
import { busy } from "./busy";
import { pressed } from "./keys";
import { SHORTCUTS, type ShortcutID } from "./list";

/** Returns false where there is nothing to do: the browser then gets the key. */
type Handler = (e: KeyboardEvent) => unknown;
type Handlers = Partial<Record<ShortcutID, Handler | false | undefined>>;

const NONE: Handlers = {};

const mounted = new Set<() => readonly ShortcutID[]>();

/** The shortcuts that do something on the page as it is now. */
export const offered = (): ReadonlySet<ShortcutID> => new Set([...mounted].flatMap((ids) => ids()));

/** useOffered names shortcuts that an element of the page handles itself. */
export function useOffered(...ids: readonly ShortcutID[]) {
    const now = useRef(ids);
    useLayoutEffect(() => {
        now.current = ids;
    });
    useEffect(() => {
        const read = () => now.current;
        mounted.add(read);
        return () => void mounted.delete(read);
    }, []);
}

/** useShortcuts handles shortcuts wherever the focus is. One without a handler is not offered. */
export function useShortcuts(all: Handlers) {
    // Of two hosts side by side, the keys are for one.
    const handlers = useFront() ? all : NONE;
    const ids = (Object.keys(handlers) as ShortcutID[]).filter((id) => handlers[id]);
    useOffered(...ids);
    const now = useRef(handlers);
    useLayoutEffect(() => {
        now.current = handlers;
    });
    useEffect(() => {
        const listen = (first: boolean) => (e: KeyboardEvent) => {
            for (const id of Object.keys(now.current) as ShortcutID[]) {
                const run = now.current[id];
                const { reach } = SHORTCUTS[id];
                if (!run || (reach === "everywhere") !== first || !pressed(e, id)) continue;
                if (!reach && (e.defaultPrevented || busy(e.target))) continue;
                if (run(e) === false) continue;
                e.preventDefault();
                if (first) e.stopPropagation();
                return;
            }
        };
        // A terminal takes every key that reaches it.
        const before = listen(true);
        const after = listen(false);
        window.addEventListener("keydown", before, { capture: true });
        window.addEventListener("keydown", after);
        return () => {
            window.removeEventListener("keydown", before, { capture: true });
            window.removeEventListener("keydown", after);
        };
    }, []);
}
