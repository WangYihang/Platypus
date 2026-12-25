import { type RefObject, useCallback, useEffect, useRef, useState } from "react";

import { writeText } from "@/lib/clipboard";
import { humanizeError } from "@/lib/humanizeError";

import { useKeepWorking } from "@/hosttabs/useKeepWorking";
import { type OwnShare, followGuests } from "@/share/owner";

import { endText, hostWentAway } from "./end";
import type { Certificate, Desktop, Events, Quality, Viewer } from "./viewer";

type Answer = Parameters<Events["onSignIn"]>[1];

export type State =
    | { at: "idle"; message?: string; hostWentAway?: boolean }
    | { at: "connecting" }
    | { at: "signIn"; needs: string[]; answer: Answer }
    | { at: "certificate"; certificate: Certificate; accept: () => void }
    | { at: "open" };

async function open(at: HTMLElement, desktop: Desktop, quality: Quality, on: Events): Promise<Viewer> {
    if (desktop.protocol === "rdp") return (await import("./rdp")).openRDP(at, desktop, on);
    return (await import("./vnc")).openVNC(at, desktop, quality, on);
}

/** useDesktop shows one desktop at a time in the element of screen. share is there while it can be shared. */
export function useDesktop(screen: RefObject<HTMLElement | null>, quality: Quality) {
    const viewer = useRef<Viewer | null>(null);
    const [state, setState] = useState<State>({ at: "idle" });
    useKeepWorking(state.at !== "idle");
    const [silent, setSilent] = useState(false);
    const [shareID, setShareID] = useState<string>();
    const [share, setShare] = useState<OwnShare>();
    useEffect(() => (shareID ? followGuests(shareID, setShare) : undefined), [shareID]);

    const stop = useCallback(() => {
        viewer.current?.close();
        viewer.current = null;
        screen.current?.replaceChildren();
        setShareID(undefined);
        setShare(undefined);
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
        setSilent(false);
        let wasOpen = false;
        const ended = (message: string, away = false) => {
            stop();
            setState({ at: "idle", message, hostWentAway: away });
        };
        const connecting =
            <T extends unknown[]>(next: (...args: T) => void) =>
            (...args: T) => {
                setState({ at: "connecting" });
                next(...args);
            };
        try {
            const opened = await open(screen.current, desktop, quality, {
                onSignIn: (needs, answer) => setState({ at: "signIn", needs, answer: connecting(answer) }),
                onCertificate: (certificate, accept) => setState({ at: "certificate", certificate, accept: connecting(accept) }),
                onOpen: () => {
                    wasOpen = true;
                    setState({ at: "open" });
                },
                onSilent: setSilent,
                onShare: setShareID,
                onCopied: (text) => void writeText(text),
                onEnd: (reason) => ended(endText(reason, wasOpen, desktop.protocol), hostWentAway(reason)),
            });
            if (gone.current) opened.close();
            else viewer.current = opened;
        } catch (e) {
            ended(humanizeError(e));
        }
    }
    return { state, silent, viewer, start, stop, share, id: shareID };
}
