import { button, key, locks, messages, move, typed, wheel } from "./rdpInput";
import type { Keys } from "./viewer";

const WHEEL_STEP = 50; // pixels, as noVNC has it

/** What a browser cannot type into the canvas by itself. */
export const rdpKeys = (controls: Controls): Keys => ({
    // i18n-ignore: codes of a KeyboardEvent
    ctrlAltDel: () => controls.press("ControlLeft", "AltLeft", "Delete"),
    type: (text) => controls.send(typed(text)),
});

/** Sends what is typed and clicked in the canvas. */
export class Controls {
    to?: (message: Uint8Array<ArrayBuffer>) => void;
    private readonly down = new Set<string>();
    private readonly turned = { x: 0, y: 0 };
    private toldLocks = false;

    constructor(private readonly canvas: HTMLCanvasElement) {
        canvas.addEventListener("keydown", (e) => this.key(e, true));
        canvas.addEventListener("keyup", (e) => this.key(e, false));
        canvas.addEventListener("focus", () => (this.toldLocks = false));
        canvas.addEventListener("blur", () => this.release());
        canvas.addEventListener("contextmenu", (e) => e.preventDefault());
        canvas.addEventListener("pointermove", (e) => this.send([move(...this.place(e))]));
        canvas.addEventListener("pointerdown", (e) => canvas.setPointerCapture(e.pointerId));
        // Pointer events tell only of the first button that goes down.
        canvas.addEventListener("mousedown", (e) => this.button(e, true));
        canvas.addEventListener("mouseup", (e) => this.button(e, false));
        canvas.addEventListener("wheel", (e) => this.wheel(e), { passive: false });
    }

    send(events: number[][]) {
        for (const message of messages(events)) this.to?.(message);
    }

    /** Presses keys together. */
    press(...codes: string[]) {
        this.send([...codes.map((code) => key(code, true)!), ...codes.toReversed().map((code) => key(code, false)!)]);
    }

    private key(e: KeyboardEvent, down: boolean) {
        const event = key(e.code, down);
        if (!event) return;
        e.preventDefault();
        const events = [event];
        // Browsers differ in whether a key that turns one counts already.
        if (!this.toldLocks && !e.code.endsWith("Lock")) {
            this.toldLocks = true;
            events.unshift(locks(e.getModifierState("CapsLock"), e.getModifierState("NumLock"), e.getModifierState("ScrollLock")));
        }
        this.send(events);
        if (down) this.down.add(e.code);
        else this.down.delete(e.code);
        // macOS does not tell of keys that go up while Command is down.
        if (!down && e.code.startsWith("Meta")) this.release();
    }

    private release() {
        this.send([...this.down].map((code) => key(code, false)!));
        this.down.clear();
    }

    private button(e: MouseEvent, down: boolean) {
        e.preventDefault();
        if (down) this.canvas.focus();
        this.send([button(e.button, down, ...this.place(e))]);
    }

    private wheel(e: WheelEvent) {
        e.preventDefault();
        const lines = e.deltaMode === WheelEvent.DOM_DELTA_PIXEL ? 1 : 19;
        this.turned.x += e.deltaX * lines;
        this.turned.y += e.deltaY * lines;
        for (const axis of ["x", "y"] as const) {
            if (Math.abs(this.turned[axis]) < WHEEL_STEP) continue;
            const forward = this.turned[axis] > 0;
            this.turned[axis] = 0;
            this.send([wheel(axis === "x", (axis === "x") === forward ? 1 : -1, ...this.place(e))]);
        }
    }

    /** Where the desktop has it: the picture is scaled, in the middle of the canvas. */
    private place(e: MouseEvent): [x: number, y: number] {
        const { width, height } = this.canvas;
        const box = this.canvas.getBoundingClientRect();
        const scale = Math.min(box.width / width, box.height / height);
        const within = (value: number, size: number) => Math.round(Math.min(Math.max(value, 0), size - 1));
        return [
            within((e.clientX - box.left - (box.width - width * scale) / 2) / scale, width),
            within((e.clientY - box.top - (box.height - height * scale) / 2) / scale, height),
        ];
    }
}
