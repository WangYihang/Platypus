import { useEffect, useRef, useState } from "react";

import { type Ended, stayConnected } from "./socket";

// The guest's side of a shared terminal: internal/share/people.go.

export interface About {
    owner: string;
    host_id: string;
    host: string;
    container?: string;
    /** "on", "off" or "failed" */
    recorded: string;
}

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

type FromServer = ({ type: "about" } & About) | ({ type: "size" } & Size) | ({ type: "state" } & GuestState);

/** What draws the terminal, in the order in which it comes. */
export interface Screen {
    /** Another connection: what was drawn does not hold. */
    clear: () => void;
    size: (size: Size) => void;
    output: (data: Uint8Array) => void;
}

const encoder = new TextEncoder();

/** useGuest looks on at a terminal. Draw on the screen that the ref holds. */
export function useGuest(projectID: string, id: string, uninvited: boolean) {
    const screen = useRef<Screen>(null);
    const send = useRef<(data: string | Uint8Array<ArrayBuffer>) => void>(() => {});
    const [about, setAbout] = useState<About>();
    const [size, setSize] = useState<Size>();
    const [state, setState] = useState<GuestState>();
    const [ended, setEnded] = useState<Ended>();

    useEffect(() => {
        const path = `/api/v1/projects/${encodeURIComponent(projectID)}/shared/${encodeURIComponent(id)}/ws`;
        return stayConnected(uninvited ? `${path}?uninvited=true` : path, {
            onOpen: (to) => {
                send.current = to;
                screen.current?.clear();
            },
            onMessage: (data) => {
                if (typeof data !== "string") return screen.current?.output(data);
                const message = JSON.parse(data) as FromServer;
                if (message.type === "about") setAbout(message);
                else if (message.type === "state") setState(message);
                else {
                    setSize(message);
                    screen.current?.size(message);
                }
            },
            onAway: () => setState(undefined),
            onEnd: (why) => {
                setState(undefined);
                setEnded(why);
            },
        });
    }, [projectID, id, uninvited]);

    return {
        screen,
        about,
        size,
        /** None while there is no connection. */
        state,
        ended,
        ask: () => send.current(JSON.stringify({ type: "ask" })),
        /** For the whole screen again. */
        redraw: () => send.current(JSON.stringify({ type: "redraw" })),
        stop: () => send.current(JSON.stringify({ type: "stop" })),
        type: (text: string) => send.current(encoder.encode(text)),
    };
}
