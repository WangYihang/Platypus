import { type TouchEvent, useRef, type WheelEvent } from "react";

/** Pixels a finger may move and still tap. */
const SLACK = 10;

/**
 * useScrollPast returns the handlers of a box around a MeshGraph in a page
 * that scrolls: the wheel zooms the graph only with ctrl or cmd, and one
 * finger scrolls the page. Cytoscape would keep both for itself.
 */
export function useScrollPast() {
    const start = useRef<{ x: number; y: number } | null>(null);
    return {
        onWheelCapture(e: WheelEvent) {
            if (!e.ctrlKey && !e.metaKey) e.stopPropagation();
        },
        onTouchStartCapture({ touches }: TouchEvent) {
            start.current = touches.length === 1 ? { x: touches[0].clientX, y: touches[0].clientY } : null;
        },
        onTouchMoveCapture(e: TouchEvent) {
            if (e.touches.length !== 1) return;
            e.stopPropagation();
            const [{ clientX, clientY }] = Array.from(e.touches);
            if (!start.current || Math.hypot(clientX - start.current.x, clientY - start.current.y) < SLACK) return;
            start.current = null;
            // Cytoscape did not see the finger move and would take its end
            // for a tap.
            window.dispatchEvent(new Event("touchcancel"));
        },
    };
}
