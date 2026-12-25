// The input of RDP as it is sent ([MS-RDPBCGR] 2.2.8.1.2). internal/rdp/input.go
// reads the same for the recording.

const KEY = 0 << 5;
const MOUSE = 1 << 5;
const MOUSE_SIDE = 2 << 5;
const LOCKS = 3 << 5;
const CHARACTER = 4 << 5;

const RELEASED = 1;
const EXTENDED = 2;

const DOWN = 0x8000;
const MOVED = 0x0800;
const WHEEL = 0x0200;
const WHEEL_ACROSS = 0x0400;
/** By the button of a MouseEvent. */
const BUTTONS = [0x1000, 0x4000, 0x2000];

/** Places in hexadecimal, and the codes of the keys that lie there one after the
 *  other. Those with e0 before the place are sent with EXTENDED. */
// i18n-ignore: codes of a KeyboardEvent
const ROWS = `
01 Escape Digit1 Digit2 Digit3 Digit4 Digit5 Digit6 Digit7 Digit8 Digit9 Digit0 Minus Equal Backspace Tab
10 KeyQ KeyW KeyE KeyR KeyT KeyY KeyU KeyI KeyO KeyP BracketLeft BracketRight Enter ControlLeft
1e KeyA KeyS KeyD KeyF KeyG KeyH KeyJ KeyK KeyL Semicolon Quote Backquote ShiftLeft Backslash
2c KeyZ KeyX KeyC KeyV KeyB KeyN KeyM Comma Period Slash ShiftRight NumpadMultiply AltLeft Space CapsLock
3b F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 NumLock ScrollLock Numpad7 Numpad8 Numpad9 NumpadSubtract
4b Numpad4 Numpad5 Numpad6 NumpadAdd Numpad1 Numpad2 Numpad3 Numpad0 NumpadDecimal
56 IntlBackslash F11 F12
70 KanaMode
73 IntlRo
79 Convert
7b NonConvert
7d IntlYen
e01c NumpadEnter ControlRight
e035 NumpadDivide
e037 PrintScreen AltRight
e046 Pause Home ArrowUp PageUp
e04b ArrowLeft
e04d ArrowRight
e04f End ArrowDown PageDown Insert Delete
e05b MetaLeft MetaRight ContextMenu`;

const PLACES = new Map(
    ROWS.trim()
        .split("\n")
        .flatMap((row) => {
            const [first = "", ...codes] = row.split(" ");
            return codes.map((code, i): [string, number] => [code, parseInt(first, 16) + i]);
        }),
);

type Event = number[];

const u16 = (value: number) => [value & 0xff, (value >> 8) & 0xff];

/** A key by the code of its KeyboardEvent, or undefined if RDP has none for it. */
export function key(code: string, down: boolean): Event | undefined {
    const place = PLACES.get(code);
    if (place === undefined) return undefined;
    return [KEY | (down ? 0 : RELEASED) | (place > 0xff ? EXTENDED : 0), place & 0xff];
}

/** Which of these keys are on: the host may have them otherwise. */
export const locks = (caps: boolean, num: boolean, scroll: boolean): Event => [LOCKS | (scroll ? 1 : 0) | (num ? 2 : 0) | (caps ? 4 : 0)];

export const move = (x: number, y: number): Event => [MOUSE, ...u16(MOVED), ...u16(x), ...u16(y)];

/** button is that of a MouseEvent: 3 and 4 are at the side. */
export function button(which: number, down: boolean, x: number, y: number): Event {
    const side = which > 2;
    const flags = (side ? which - 2 : BUTTONS[which]!) | (down ? DOWN : 0);
    return [side ? MOUSE_SIDE : MOUSE, ...u16(flags), ...u16(x), ...u16(y)];
}

/** One step of the wheel: up and to the right are positive. */
export function wheel(across: boolean, step: 1 | -1, x: number, y: number): Event {
    // 120 is a step, in two's complement of 9 bits.
    return [MOUSE, ...u16((across ? WHEEL_ACROSS : WHEEL) | ((step * 120) & 0x1ff)), ...u16(x), ...u16(y)];
}

/** The keys of a text, whatever keyboard the host has. */
export function typed(text: string): Event[] {
    return Array.from(text.replaceAll("\r\n", "\n")).flatMap((char) => {
        // i18n-ignore: codes of a KeyboardEvent
        const code = char === "\n" ? "Enter" : char === "\t" ? "Tab" : undefined;
        if (code) return [key(code, true)!, key(code, false)!];
        const units = Array.from({ length: char.length }, (_, i) => u16(char.charCodeAt(i)));
        return [0, RELEASED].flatMap((flag) => units.map((unit) => [CHARACTER | flag, ...unit]));
    });
}

/** Messages with the events, at most 15 in each. */
export function messages(events: Event[]): Uint8Array<ArrayBuffer>[] {
    const out = [];
    for (let i = 0; i < events.length; i += 15) {
        const some = events.slice(i, i + 15);
        const body = some.flat();
        const size = body.length + 3;
        out.push(new Uint8Array([some.length << 2, 0x80 | (size >> 8), size & 0xff, ...body]));
    }
    return out;
}
