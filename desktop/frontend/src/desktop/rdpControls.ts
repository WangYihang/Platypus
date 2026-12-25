import { button, key, locks, messages, move, typed, wheel } from "./rdpInput";
import type { Keys } from "./viewer";

const WHEEL_STEP = 50; // pixels, as noVNC has it

/** What a browser cannot type into the canvas by itself. */
export const rdpKeys = (controls: Controls): Keys => ({
    // i18n-ignore: codes of a KeyboardEvent
    ctrlAltDel: () => controls.press("ControlLeft", "AltLeft", "Delete"),
    type: (text) => {
        const events = typed(text);
        controls.send(events);
        return events.length;
    },
});

/** Sends what is typed in the canvas and clicked in screen, once it is told where to. Until then it touches nothing. */
export class Controls {
    private to?: (message: Uint8Array<ArrayBuffer>) => void;
    private readonly down = new Set<string>();
    private readonly turned = { x: 0, y: 0 };
    private toldLocks = false;

    constructor(
        private readonly canvas: HTMLCanvasElement,
        screen: HTMLElement = canvas,
    ) {
        const on = <K extends keyof HTMLElementEventMap>(at: HTMLElement, type: K, act: (e: HTMLElementEventMap[K]) => void) =>
            at.addEventListener(type, (e) => this.to && act(e), { passive: false });
        on(canvas, "keydown", (e) => this.key(e, true));
        on(canvas, "keyup", (e) => this.key(e, false));
        on(canvas, "focus", () => (this.toldLocks = false));
        on(canvas, "blur", () => this.release());
        on(screen, "contextmenu", (e) => e.preventDefault());
        on(screen, "pointermove", (e) => this.send([move(...this.place(e))]));
        on(screen, "pointerdown", (e) => screen.setPointerCapture(e.pointerId));
        // Pointer events tell only of the first button that goes down.
        on(screen, "mousedown", (e) => this.button(e, true));
        on(screen, "mouseup", (e) => this.button(e, false));
        on(screen, "wheel", (e) => this.wheel(e));
    }

    /** Without to, it stops. */
    control(to?: (message: Uint8Array<ArrayBuffer>) => void) {
        this.down.clear();
        this.toldLocks = false;
        this.to = to;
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
        e.stopPropagation(); // Ctrl+K, for example, is not for the page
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
