import { toast } from "sonner";

import { t } from "@/i18n";
import { readText } from "@/lib/clipboard";

import type { Viewer } from "./viewer";

/** MaxClipboard of internal/rfb, which ends a connection that sends more. */
export const MAX_PASTE = 1 << 20;

const PROVIDES_TEXT = [0x10, 0, 0, 1];

/** As the extended form has it: UTF-8 with CRLF and a zero at the end. */
const encode = (text: string) => new TextEncoder().encode(text.replace(/\r\n|\r|\n/g, "\r\n") + "\0");

const codes = (text: string) => Array.from(text, (char) => char.charCodeAt(0));

/** A text for the clipboard of a desktop as one message of RFB, for a desktop that takes all characters or only Latin ones. */
export async function cutText(text: string, unicode: boolean): Promise<Uint8Array<ArrayBuffer>> {
    if (!unicode) return message(text.length, Uint8Array.from(codes(text)));
    const bytes = encode(text);
    const size = new Uint8Array(4);
    new DataView(size.buffer).setUint32(0, bytes.length);
    const packed = await new Response(new Blob([size, bytes]).stream().pipeThrough(new CompressionStream("deflate"))).arrayBuffer();
    return message(-4 - packed.byteLength, new Uint8Array([...PROVIDES_TEXT, ...new Uint8Array(packed)]));
}

function message(size: number, body: Uint8Array) {
    const whole = new Uint8Array(8 + body.length);
    whole[0] = 6;
    new DataView(whole.buffer).setInt32(4, size);
    whole.set(body, 8);
    return whole;
}

type Pastes = Pick<Viewer, "paste" | "latinOnly" | "focus">;

/** Puts what is in the clipboard of the user into a desktop. */
export async function pasteInto(viewer: Pastes | null | undefined) {
    try {
        const text = await readText();
        if (encode(text).length > MAX_PASTE) toast.error(t("desktop:bar.pasteTooLong"));
        else if (viewer?.latinOnly?.() && codes(text).some((code) => code > 0xff)) toast.error(t("desktop:bar.pasteLatin"));
        else await viewer?.paste?.(text);
        viewer?.focus();
    } catch {
        toast.error(t("desktop:bar.pasteFailed"));
    }
}
