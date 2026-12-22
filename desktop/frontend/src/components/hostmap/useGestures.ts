import { type RefObject, useEffect } from "react";

import type { MapEngine } from "./engine";

/** Pixels a press may move and still be a press. */
const SLACK = 4;

/** useGestures lets a pointer drag the map, the wheel and two fingers zoom it. */
export function useGestures(target: RefObject<HTMLElement | null>, engine: MapEngine | null) {
    useEffect(() => {
        const el = target.current;
        if (!el || !engine) return;
        const down = new Map<number, { x: number; y: number }>();
        let dragging = false;

        const fromMiddle = (x: number, y: number): [number, number] => {
            const box = el.getBoundingClientRect();
            return [x - box.left - box.width / 2, y - box.top - box.height / 2];
        };
        const press = (e: PointerEvent) => {
            engine.hold();
            if (e.button !== 0) return;
            if (down.size === 0) dragging = false;
            down.set(e.pointerId, { x: e.clientX, y: e.clientY });
        };
        const drag = (e: PointerEvent) => {
            const was = down.get(e.pointerId);
            if (!was) return;
            const [dx, dy] = [e.clientX - was.x, e.clientY - was.y];
            if (!dragging) {
                if (down.size === 1 && Math.hypot(dx, dy) < SLACK) return;
                dragging = true;
                // Only now: a captured press would not reach a marker.
                for (const id of down.keys()) el.setPointerCapture(id);
            }
            const other = [...down].find(([id]) => id !== e.pointerId)?.[1];
            down.set(e.pointerId, { x: e.clientX, y: e.clientY });
            if (!other) return engine.pan(dx, dy);
            const spread = (p: { x: number; y: number }) => Math.max(1, Math.hypot(p.x - other.x, p.y - other.y));
            const middle = fromMiddle((e.clientX + other.x) / 2, (e.clientY + other.y) / 2);
            engine.pan(dx / 2, dy / 2);
            engine.zoom(spread({ x: e.clientX, y: e.clientY }) / spread(was), ...middle);
        };
        const lift = (e: PointerEvent) => void down.delete(e.pointerId);
        // The click at the end of a drag is not one on a marker.
        const click = (e: MouseEvent) => {
            if (dragging) e.stopPropagation();
            dragging = false;
        };
        const wheel = (e: WheelEvent) => {
            e.preventDefault();
            const pixels = e.deltaMode === WheelEvent.DOM_DELTA_LINE ? e.deltaY * 16 : e.deltaY;
            // A pinch on a touchpad is a wheel with ctrl, in small steps.
            engine.zoom(Math.exp(-pixels * (e.ctrlKey ? 0.01 : 0.002)), ...fromMiddle(e.clientX, e.clientY));
        };
        const hold = () => engine.hold();

        el.addEventListener("pointerdown", press);
        el.addEventListener("pointermove", drag);
        el.addEventListener("pointerup", lift);
        el.addEventListener("pointercancel", lift);
        el.addEventListener("click", click, true);
        el.addEventListener("wheel", wheel, { passive: false });
        el.addEventListener("focusin", hold);
        return () => {
            el.removeEventListener("pointerdown", press);
            el.removeEventListener("pointermove", drag);
            el.removeEventListener("pointerup", lift);
            el.removeEventListener("pointercancel", lift);
            el.removeEventListener("click", click, true);
            el.removeEventListener("wheel", wheel);
            el.removeEventListener("focusin", hold);
        };
    }, [target, engine]);
}
