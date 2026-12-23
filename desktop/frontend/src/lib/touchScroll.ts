import type { Terminal } from "@xterm/xterm";

// touchScroll scrolls a terminal with a finger: xterm knows no touch. A
// full-screen program gets turns of the wheel instead, as from a mouse.
export function touchScroll(term: Terminal, el: HTMLElement): () => void {
    let y: number | undefined;
    const start = (e: TouchEvent) => {
        y = e.touches.length === 1 ? e.touches[0]?.clientY : undefined;
    };
    const move = (e: TouchEvent) => {
        const [touch] = e.touches;
        if (y === undefined || !touch) return;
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
