import { t } from "@/i18n";
import { getSession } from "@/lib/auth";
import { dropDead, onSeenAgain } from "@/lib/comeBack";

import { watchSilence } from "./silence";

// What the page knows of a desktop, whichever protocol it speaks.

export interface Desktop {
    projectID: string;
    agentID: string;
    protocol: string;
    port: string;
    /** What the page said about it. */
    recorded: boolean;
}

export interface Credentials {
    username: string;
    password: string;
}

export interface Events {
    /** The desktop wants these: "username", "password". */
    onSignIn: (needs: string[], answer: (credentials: Credentials) => void) => void;
    /** Nobody accepted the certificate of the desktop so far, or it is another one now. */
    onCertificate: (certificate: Certificate, accept: () => void) => void;
    onOpen: () => void;
    /** Nothing arrives any more, or it does again. */
    onSilent: (silent: boolean) => void;
    /** The desktop can be shared by this ID. */
    onShare: (id: string) => void;
    /** Text that was copied on the host. */
    onCopied: (text: string) => void;
    /** reason is that of the WebSocket. lost: its connection broke, and nobody ended the
     *  desktop. Not called after close. */
    onEnd: (reason: string, lost: boolean) => void;
}

export interface Certificate {
    changed: boolean;
    sha256: string;
}

export interface Viewer extends Keys {
    close: () => void;
    focus: () => void;
    setQuality?: (quality: Quality) => void;
}

/** What a browser cannot type into a desktop by itself. */
export interface Keys {
    ctrlAltDel: () => void;
    /** Returns how many keys went up or down. */
    type: (text: string) => number;
    /** Puts text into the clipboard of the host and presses Ctrl+V there. */
    paste?: (text: string) => void | Promise<void>;
    /** The clipboard of the host takes no other characters. */
    latinOnly?: () => boolean;
}

/** Picture quality, from noVNC's 0 to 9, and how hard the host packs it. */
export const QUALITIES = {
    sharp: { quality: 9, compression: 2 },
    balanced: { quality: 6, compression: 2 },
    slow: { quality: 2, compression: 6 },
} as const;
export type Quality = keyof typeof QUALITIES;

export function desktopPath({ projectID, agentID, protocol, port, recorded }: Desktop, certificate?: string): string {
    const query = new URLSearchParams({ protocol, port, recorded: String(recorded), alive: "true", tell_id: "true", ...(certificate && { certificate }) });
    return `/api/v1/projects/${encodeURIComponent(projectID)}/agents/${encodeURIComponent(agentID)}/desktop/ws?${query}`;
}

/** The server says every 5 seconds that all is well. */
const HEARD_WITHIN_MS = 6_000;

/** certificate is the SHA-256 of one that the user accepts. */
export function socketFor(desktop: Desktop, on: Events, certificate?: string): WebSocket {
    const session = getSession();
    if (!session) throw new Error(t("common:error.notConnected"));
    // A browser cannot send the token in a header here: see App.web.ts.
    const socket = new WebSocket(session.serverURL.replace(/^http/, "ws") + desktopPath(desktop, certificate), ["desktop", "Bearer." + session.sessionToken]);
    // The texts are for this page. Whoever reads the desktop, later, does not get them.
    const silence = watchSilence(on.onSilent);
    let dead: ReturnType<typeof setTimeout> | undefined;
    const unwatch = onSeenAgain(() => {
        if (socket.readyState === WebSocket.OPEN) dead ??= setTimeout(() => dropDead(socket), HEARD_WITHIN_MS);
    });
    const heard = () => {
        clearTimeout(dead);
        dead = undefined;
    };
    socket.addEventListener("close", () => {
        silence.stop();
        unwatch();
        heard();
    });
    socket.addEventListener("message", (e: MessageEvent<unknown>) => {
        heard();
        if (typeof e.data !== "string") return silence.heard();
        e.stopImmediatePropagation();
        const { id } = JSON.parse(e.data) as { id?: string };
        if (id) on.onShare(id);
        else silence.alive();
    });
    return socket;
}
