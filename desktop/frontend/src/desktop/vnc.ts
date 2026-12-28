import type RFBType from "@novnc/novnc";

import { isBroken } from "@/lib/comeBack";

import { typeText } from "./keysym";
import { type Desktop, type Events, type Keys, QUALITIES, type Quality, type Viewer, socketFor } from "./viewer";

const CONTROL = 0xffe3;
const LETTER_V = 0x76;
const CAPS_LOCK = 0xffe5;
const TEXT = 1;
const NOTIFY = 1 << 27;

export function pressPaste(rfb: RFBType) {
    rfb.sendKey(CONTROL, "ControlLeft", true);
    rfb.sendKey(LETTER_V, "KeyV");
    rfb.sendKey(CONTROL, "ControlLeft", false);
}

/** What a browser cannot type into rfb by itself. */
export const vncKeys = (rfb: RFBType): Keys => ({
    ctrlAltDel: () => rfb.sendCtrlAltDel(),
    type: (text) => {
        // QEMU leaves it to the browser that Caps Lock turns letters round. It
        // stays off: noVNC sets it as on the user's keyboard at the next key.
        if (rfb._remoteCapsLock) {
            rfb.sendKey(CAPS_LOCK, "CapsLock");
            rfb._remoteCapsLock = null;
        }
        return typeText(text, (keysym, down) => rfb.sendKey(keysym, null, down));
    },
    paste: (text) => {
        rfb.clipboardPasteFrom(text);
        pressPaste(rfb);
    },
    // As in clipboardPasteFrom.
    latinOnly: () => !(rfb._clipboardServerCapabilitiesFormats[TEXT] && rfb._clipboardServerCapabilitiesActions[NOTIFY]),
});

/** Shows a desktop in an element. */
export async function openVNC(at: HTMLElement, desktop: Desktop, quality: Quality, on: Events): Promise<Viewer> {
    const { default: RFB } = await import("@novnc/novnc");
    const socket = socketFor(desktop, on);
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
        on.onEnd(refused || e.reason, !refused && isBroken(e.code));
    });
    return {
        close: () => {
            if (!closed) rfb.disconnect();
            closed = true;
        },
        focus: () => rfb.focus(),
        setQuality,
        ...vncKeys(rfb),
    };
}
