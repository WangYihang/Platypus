import { type RefObject, useCallback, useEffect, useRef, useState } from "react";

import { ApiError } from "@/lib/apiError";
import { authFetch } from "@/lib/auth";
import { waitToComeBack } from "@/lib/comeBack";
import { writeText } from "@/lib/clipboard";
import { humanizeError } from "@/lib/humanizeError";

import { useKeepWorking } from "@/hosttabs/useKeepWorking";
import { type OwnShare, followGuests } from "@/share/owner";

import { endText, hostWentAway } from "./end";
import { type Certificate, type Desktop, type Events, type Quality, type Viewer, desktopPath } from "./viewer";

/** How one connection ended. error: it did not begin. */
interface Over {
    reason: string;
    lost: boolean;
    opened: boolean;
    error?: string;
}

type Answer = Parameters<Events["onSignIn"]>[1];

export type State =
    | { at: "idle"; message?: string; hostWentAway?: boolean }
    | { at: "connecting" }
    /** again: it was open, and the connection broke. */
    | { at: "signIn"; needs: string[]; answer: Answer; again: boolean }
    | { at: "certificate"; certificate: Certificate; accept: () => void }
    | { at: "open" }
    /** It was open, the connection broke, and the page connects again. */
    | { at: "away" };

async function open(at: HTMLElement, desktop: Desktop, quality: Quality, on: Events): Promise<Viewer> {
    if (desktop.protocol === "rdp") return (await import("./rdp")).openRDP(at, desktop, on);
    return (await import("./vnc")).openVNC(at, desktop, quality, on);
}

/** Why another try is of no use, or nothing if it may help. A browser does not say why there
 *  was no WebSocket: the same request without one does. */
async function whyNotAgain(desktop: Desktop, signal: AbortSignal): Promise<string | undefined> {
    try {
        await authFetch(desktopPath(desktop), { signal });
    } catch (e) {
        if (e instanceof ApiError ? e.status !== 400 && e.status < 500 && e.status !== 429 : (e as Error).name === "SessionExpiredError") return humanizeError(e);
    }
    return undefined;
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

    /** Aborted when nobody wants the desktop any more. */
    const wanted = useRef<AbortController>(null);
    const clear = useCallback(() => {
        viewer.current?.close();
        viewer.current = null;
        screen.current?.replaceChildren();
        setShareID(undefined);
        setShare(undefined);
    }, [screen]);
    const stop = useCallback(() => {
        wanted.current?.abort();
        clear();
        setState({ at: "idle" });
    }, [clear]);
    // Leaving the page ends the desktop.
    useEffect(
        () => () => {
            wanted.current?.abort();
            viewer.current?.close();
            viewer.current = null;
        },
        [],
    );

    // Not before the picture is there: what is hidden takes no focus.
    useEffect(() => {
        if (state.at === "open") viewer.current?.focus();
    }, [state.at]);

    async function start(desktop: Desktop) {
        wanted.current?.abort();
        const { signal } = (wanted.current = new AbortController());
        setState({ at: "connecting" });
        let wasOpen = false;
        const ended = (message: string, away = false) => {
            if (signal.aborted) return;
            stop();
            setState({ at: "idle", message, hostWentAway: away });
        };
        // One connection after the other. The password is not kept: a desktop that wants one asks again.
        for (let failures = 0; ; failures++) {
            const { reason, lost, opened, error } = await connection(desktop, signal, wasOpen);
            wasOpen ||= opened;
            if (signal.aborted) return;
            if (error) return ended(error);
            if (!lost || !wasOpen) return ended(endText(reason, wasOpen, desktop.protocol), hostWentAway(reason));
            clear();
            setState({ at: "away" });
            if (opened) failures = 0;
            const why = opened ? undefined : await whyNotAgain(desktop, signal);
            if (why) return ended(why);
            await waitToComeBack(failures, signal).catch(() => {});
            if (signal.aborted) return;
        }
    }

    /** Shows the desktop until its connection ends. again: it was open before. */
    function connection(desktop: Desktop, signal: AbortSignal, again: boolean): Promise<Over> {
        const connecting =
            <T extends unknown[]>(next: (...args: T) => void) =>
            (...args: T) => {
                setState({ at: again ? "away" : "connecting" });
                next(...args);
            };
        setSilent(false);
        return new Promise((resolve) => {
            let opened = false;
            // Late news of a desktop that nobody wants any more changes nothing.
            const tell = (state: State) => signal.aborted || setState(state);
            open(screen.current!, desktop, quality, {
                onSignIn: (needs, answer) => tell({ at: "signIn", needs, answer: connecting(answer), again }),
                onCertificate: (certificate, accept) => tell({ at: "certificate", certificate, accept: connecting(accept) }),
                onOpen: () => {
                    opened = true;
                    tell({ at: "open" });
                },
                onSilent: setSilent,
                onShare: setShareID,
                onCopied: (text) => void writeText(text),
                onEnd: (reason, lost) => resolve({ reason, lost, opened }),
            }).then(
                (now) => {
                    if (signal.aborted) now.close();
                    else viewer.current = now;
                },
                (e: unknown) => resolve({ reason: "", lost: false, opened, error: humanizeError(e) }),
            );
        });
    }
    return { state, silent, viewer, start, stop, share, id: shareID };
}
