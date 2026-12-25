import type { Terminal } from "@xterm/xterm";

// touchScroll scrolls a terminal with a finger: xterm knows no touch. A
// full-screen program gets turns of the wheel instead, as from a mouse. around
// is a box that the terminal may be too large for: its own scrolling goes first.
export function touchScroll(term: Terminal, el: HTMLElement, around?: HTMLElement): () => void {
    let y: number | undefined;
    let from: { x: number; y: number } | undefined;
    const start = (e: TouchEvent) => {
        const [touch] = e.touches;
        from = touch && e.touches.length === 1 ? { x: touch.clientX, y: touch.clientY } : undefined;
        y = from?.y;
    };
    const move = (e: TouchEvent) => {
        const [touch] = e.touches;
        if (y === undefined || !touch) return;
        if (from && around && movesBox(around, from.x - touch.clientX, from.y - touch.clientY)) {
            y = undefined;
            return;
        }
        // The browser leaves a movement to the page only from its first event on.
        from = undefined;
        e.preventDefault();
        const { clientX, clientY } = touch;
        const line = el.clientHeight / term.rows;
        const lines = Math.trunc((y - clientY) / line);
        if (lines === 0) return;
        y -= lines * line;
        if (term.buffer.active.type === "normal" && term.modes.mouseTrackingMode === "none") {
            term.scrollLines(lines);
            return;
        }
        const wheel = { deltaY: lines, deltaMode: WheelEvent.DOM_DELTA_LINE, clientX, clientY };
        e.target?.dispatchEvent(new WheelEvent("wheel", { ...wheel, bubbles: true, cancelable: true }));
    };
    el.addEventListener("touchstart", start, { passive: true });
    el.addEventListener("touchmove", move, { passive: false });
    return () => {
        el.removeEventListener("touchstart", start);
        el.removeEventListener("touchmove", move);
    };
}

function movesBox(box: HTMLElement, dx: number, dy: number): boolean {
    if (Math.abs(dx) > Math.abs(dy)) return box.scrollWidth > box.clientWidth;
    const left = box.scrollHeight - box.clientHeight - box.scrollTop;
    return dy > 0 ? left > 1 : box.scrollTop > 0;
}
