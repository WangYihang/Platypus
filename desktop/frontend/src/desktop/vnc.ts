import { t } from "@/i18n";
import { getSession } from "@/lib/auth";

import { typeText } from "./keysym";

export interface Desktop {
    projectID: string;
    agentID: string;
    protocol: string;
    port: string;
    /** What the page said about it. */
    recorded: boolean;
}

/** Picture quality, from noVNC's 0 to 9, and how hard the host packs it. */
export const QUALITIES = {
    sharp: { quality: 9, compression: 2 },
    balanced: { quality: 6, compression: 2 },
    slow: { quality: 2, compression: 6 },
} as const;
export type Quality = keyof typeof QUALITIES;

export interface Events {
    /** The desktop wants these: "username", "password". */
    onSignIn: (needs: string[], answer: (credentials: { username: string; password: string }) => void) => void;
    onOpen: () => void;
    /** Text that was copied on the host. */
    onCopied: (text: string) => void;
    /** reason is that of the WebSocket. Not called after close. */
    onEnd: (reason: string) => void;
}

export interface Viewer {
    close: () => void;
    focus: () => void;
    ctrlAltDel: () => void;
    type: (text: string) => void;
    /** Puts text into the clipboard of the host and presses Ctrl+V there. */
    paste: (text: string) => void;
    setQuality: (quality: Quality) => void;
}

function socketFor({ projectID, agentID, protocol, port, recorded }: Desktop): WebSocket {
    const session = getSession();
    if (!session) throw new Error(t("common:error.notConnected"));
    const query = new URLSearchParams({ protocol, port, recorded: String(recorded) });
    const path = `/api/v1/projects/${encodeURIComponent(projectID)}/agents/${encodeURIComponent(agentID)}/desktop/ws?${query}`;
    // A browser cannot send the token in a header here: see App.web.ts.
    return new WebSocket(session.serverURL.replace(/^http/, "ws") + path, ["desktop", "Bearer." + session.sessionToken]);
}

const CONTROL = 0xffe3;
const LETTER_V = 0x76;

/** Shows a desktop in an element. */
export async function openVNC(at: HTMLElement, desktop: Desktop, quality: Quality, on: Events): Promise<Viewer> {
    const { default: RFB } = await import("@novnc/novnc");
    const socket = socketFor(desktop);
    const rfb = new RFB(at, socket);
    let closed = false;
    let refused = "";
    const setQuality = (to: Quality) => {
        rfb.qualityLevel = QUALITIES[to].quality;
        rfb.compressionLevel = QUALITIES[to].compression;
    };
    rfb.scaleViewport = true;
    rfb.resizeSession = true;
    setQuality(quality);
    rfb.addEventListener("credentialsrequired", (e) => on.onSignIn(e.detail.types, (credentials) => rfb.sendCredentials(credentials)));
    rfb.addEventListener("connect", () => on.onOpen());
    rfb.addEventListener("clipboard", (e) => on.onCopied(e.detail.text));
    // noVNC then closes the socket itself, before the server says why.
    rfb.addEventListener("securityfailure", (e) => {
        refused = "desktop_refused: " + (e.detail.reason ?? "");
    });
    socket.addEventListener("close", (e) => {
        if (closed) return;
        closed = true;
        on.onEnd(refused || e.reason);
    });
    return {
        close: () => {
            if (!closed) rfb.disconnect();
            closed = true;
        },
        focus: () => rfb.focus(),
        ctrlAltDel: () => rfb.sendCtrlAltDel(),
        type: (text) => typeText(text, (keysym) => rfb.sendKey(keysym, null)),
        paste: (text) => {
            rfb.clipboardPasteFrom(text);
            rfb.sendKey(CONTROL, "ControlLeft", true);
            rfb.sendKey(LETTER_V, "KeyV");
            rfb.sendKey(CONTROL, "ControlLeft", false);
        },
        setQuality,
    };
}
