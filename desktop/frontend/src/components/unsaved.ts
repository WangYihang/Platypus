import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef } from "react";
import { create } from "zustand";

import { PageOfHost, useKeepWorking } from "@/hosttabs/useKeepWorking";

interface Options {
    /** The name of the file it is about. */
    file?: string;
    /** It is a secret that is shown only once. */
    secret?: boolean;
    /** Closes the dialog it is typed in. */
    close?: () => void;
    /** Looks again, for a form that was emptied by code. */
    still?: () => boolean;
}

/** Something typed that is lost with its page or dialog. */
export interface Unsaved extends Options {
    /** The host whose page it is on. */
    host?: string;
    /** The row of a table beneath which it is typed. */
    row?: string;
}

/** The row of a table whose details are around it. */
export const InRow = createContext("");

const all = new Set<Unsaved>();

/** What is unsaved now. */
export const unsavedNow = () => [...all].filter((u) => u.still?.() ?? true);

/** The question that LeaveGuard shows, and what goes on after Discard. */
export const useQuestion = create<{ asked: { about: readonly Unsaved[]; go: () => void } | null }>(() => ({ asked: null }));

/** Asks first if any of it is lost. */
export function discardFirst(about: readonly Unsaved[], then: () => void) {
    if (about.length === 0) return then();
    useQuestion.setState({ asked: { about, go: () => {
        about.forEach((u) => all.delete(u));
        then();
    } } });
}

/** While on, leaving the page asks first. What it returns does the same for a step within
 *  the page, such as closing a dialog. The page of a host stays, hidden, behind other tabs. */
export function useUnsaved(on: boolean, { file, secret, close, still }: Options = {}) {
    const host = useContext(PageOfHost);
    const row = useContext(InRow);
    const own = useRef<Unsaved>(undefined);
    const latest = useRef({ close, still });
    useLayoutEffect(() => {
        latest.current = { close, still };
    });
    const dialog = !!close;
    useKeepWorking(on && !dialog);
    // Before the next click, or a key pressed at once would find nothing.
    useLayoutEffect(() => {
        if (!on) return;
        const it: Unsaved = {
            host, row, file, secret,
            close: dialog ? () => latest.current.close?.() : undefined,
            still: () => latest.current.still?.() ?? true,
        };
        own.current = it;
        all.add(it);
        return () => {
            own.current = undefined;
            all.delete(it);
        };
    }, [on, host, row, file, secret, dialog]);
    useEffect(() => {
        if (!on) return;
        const ask = (e: BeforeUnloadEvent) => {
            if (latest.current.still?.() ?? true) e.preventDefault();
        };
        window.addEventListener("beforeunload", ask);
        return () => window.removeEventListener("beforeunload", ask);
    }, [on]);
    return useCallback((then: () => void) => discardFirst(unsavedNow().filter((u) => u === own.current), then), []);
}

const NO_TEXT = new Set(["checkbox", "radio", "range", "file", "search"]);

/** The fields of a dialog that the user has changed. What the page fills in, and what is put
 *  back as it was, does not count. */
export function useTyped(set: (typed: boolean) => void) {
    return useMemo(() => {
        const first = new WeakMap<EventTarget, string>();
        const changed = new Set<HTMLInputElement | HTMLTextAreaElement>();
        const text = ({ target: el }: { target: EventTarget }) =>
            el instanceof HTMLTextAreaElement || (el instanceof HTMLInputElement && !NO_TEXT.has(el.type)) ? el : undefined;
        return {
            /** Without the fields that were emptied by code, as for the next entry. */
            still: () => [...changed].some((el) => !el.isConnected || el.value !== (first.get(el) ?? "")),
            clear: () => changed.clear(),
            onFocus: (e: { target: EventTarget }) => {
                const el = text(e);
                if (el && !changed.has(el)) first.set(el, el.value);
            },
            onInput: (e: { target: EventTarget }) => {
                const el = text(e);
                if (!el) return;
                if (el.value === (first.get(el) ?? "")) changed.delete(el);
                else changed.add(el);
                set(changed.size > 0);
            },
        };
    }, [set]);
}
