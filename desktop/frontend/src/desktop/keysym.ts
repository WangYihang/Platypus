const RETURN = 0xff0d;
const TAB = 0xff09;
const SHIFT = 0xffe1;

// What a US keyboard has only with Shift.
const SHIFTED = /[A-Z~!@#$%^&*()_+{}|:"<>?]/;

/** The key that VNC has for a character: https://www.x.org/releases/X11R7.7/doc/xproto/x11protocol.html#keysym_encoding */
function keysymOf(char: string): number {
    const code = char.codePointAt(0)!;
    if (char === "\n") return RETURN;
    if (char === "\t") return TAB;
    return (code >= 0x20 && code <= 0x7e) || (code >= 0xa0 && code <= 0xff) ? code : 0x01000000 + code;
}

/** Presses the keys of a text, one by one, and returns how many went up or down. With Shift where it is needed: QEMU looks only for the key of a character. */
export function typeText(text: string, send: (keysym: number, down: boolean) => void): number {
    let keys = 0;
    for (const char of text.replaceAll("\r\n", "\n")) {
        const shifted = SHIFTED.test(char);
        if (shifted) send(SHIFT, true);
        send(keysymOf(char), true);
        send(keysymOf(char), false);
        if (shifted) send(SHIFT, false);
        keys += shifted ? 4 : 2;
    }
    return keys;
}
