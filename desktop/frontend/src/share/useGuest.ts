import { useCallback, useEffect, useRef, useState } from "react";

import { watchSilence } from "@/desktop/silence";

import type { Pointer } from "./owner";
import { type Ended, stayConnected } from "./socket";

// The guest's side of a shared terminal or desktop: internal/share/people.go.

interface Opened {
    owner: string;
    host_id: string;
    host: string;
}

export interface AboutTerminal extends Opened {
    protocol?: undefined;
    container?: string;
    /** "on", "off" or "failed" */
    recorded: string;
}

/** internal/operations/desktop_share.go */
export interface AboutDesktop extends Opened {
    protocol: "vnc" | "rdp";
    clipboard: boolean;
    /** The clipboard takes more than Latin characters. */
    unicode: boolean;
    recorded: boolean;
    width: number;
    height: number;
}

export type About = AboutTerminal | AboutDesktop;

export interface GuestState {
    /** Who else types. */
    typing?: string;
    you: "looks" | "asks" | "types";
    /** Why the last request or the right to type ended. */
    last?: "refused" | "taken_back" | "replaced" | "no_access" | "owner_away" | "stopped";
    ask_again_ms?: number;
    /** The terminal runs as another user of the host than the role names. */
    barred?: boolean;
}

export interface Size {
    columns: number;
    rows: number;
}

type FromServer = ({ type: "about" } & About) | ({ type: "size" } & Size) | ({ type: "pointer" } & Pointer) | ({ type: "state" } & GuestState) | { type: "alive" };

/** What draws the terminal or desktop, in the order in which it comes. */
export interface Screen {
    /** Another connection: what was drawn does not hold. */
    clear: () => void;
    size: (size: Size) => void;
    output: (data: Uint8Array) => void;
}

const encoder = new TextEncoder();

/** useGuest looks on at a terminal or desktop. Give setScreen what to draw on. */
export function useGuest(projectID: string, id: string, uninvited: boolean) {
    const screen = useRef<Screen>(null);
    const send = useRef<(data: string | Uint8Array<ArrayBuffer>) => void>(() => {});
    const [about, setAbout] = useState<About>();
    const [size, setSize] = useState<Size>();
    const [state, setState] = useState<GuestState>();
    const [ended, setEnded] = useState<Ended>();
    const [pointer, setPointer] = useState<Pointer>();
    const [silent, setSilent] = useState(false);
    /** Came before there was something to draw on. In development a guest's terminal
     *  starts empty: StrictMode mounts it twice, and the first one took this. */
    const early = useRef<((on: Screen) => void)[]>([]);
    const setScreen = useCallback((on: Screen | null) => {
        screen.current = on;
        if (on) early.current.splice(0).forEach((draw) => draw(on));
    }, []);

    useEffect(() => {
        const draw = (what: (on: Screen) => void) => {
            if (screen.current) what(screen.current);
            else early.current.push(what);
        };
        let silence: ReturnType<typeof watchSilence> | undefined;
        const path = `/api/v1/projects/${encodeURIComponent(projectID)}/shared/${encodeURIComponent(id)}/ws`;
        const leave = stayConnected(uninvited ? `${path}?uninvited=true` : path, {
            onOpen: (to) => {
                send.current = to;
                silence = watchSilence(setSilent);
                early.current = [];
                screen.current?.clear();
            },
            onMessage: (data) => {
                silence?.heard();
                if (typeof data !== "string") return draw((on) => on.output(data));
                const message = JSON.parse(data) as FromServer;
                if (message.type === "about") setAbout(message);
                else if (message.type === "pointer") setPointer(message);
                else if (message.type === "alive") silence?.alive();
                else if (message.type === "state") {
                    setState(message);
                    setPointer((p) => (p?.name && p.name !== message.typing ? undefined : p));
                }
                else {
                    setSize(message);
                    draw((on) => on.size(message));
                }
            },
            onAway: () => {
                silence?.stop();
                setState(undefined);
            },
            onEnd: (why) => {
                setState(undefined);
                setEnded(why);
            },
        });
        return () => {
            leave();
            silence?.stop();
        };
    }, [projectID, id, uninvited]);

    return {
        setScreen,
        about,
        size,
        /** None while there is no connection. */
        state,
        /** Of the owner, or of another guest with this name. */
        pointer,
        ended,
        /** Nothing arrives any more: only of a desktop. */
        silent,
        ask: () => send.current(JSON.stringify({ type: "ask" })),
        /** For the whole screen again. */
        redraw: () => send.current(JSON.stringify({ type: "redraw" })),
        stop: () => send.current(JSON.stringify({ type: "stop" })),
        type: (text: string) => send.current(encoder.encode(text)),
        input: (message: Uint8Array<ArrayBuffer>) => send.current(message),
        fail: (error: unknown) => setEnded({ error }),
    };
}
