import { type PointerEvent as ReactPointerEvent, useCallback, useEffect, useRef } from "react";

// useSeamDrag follows a drag that starts on the element between two panes.
// The seam keeps the pointer, so the drag goes on outside it.
export function useSeamDrag(onDrag: (e: PointerEvent) => void) {
    const latest = useRef(onDrag);
    useEffect(() => {
        latest.current = onDrag;
    });
    return useCallback((event: ReactPointerEvent<HTMLElement>) => {
        event.preventDefault();
        const seam = event.currentTarget;
        seam.setPointerCapture(event.pointerId);
        const onMove = (e: PointerEvent) => latest.current(e);
        const onUp = (e: PointerEvent) => {
            if (seam.hasPointerCapture(e.pointerId)) seam.releasePointerCapture(e.pointerId);
            window.removeEventListener("pointermove", onMove);
            window.removeEventListener("pointerup", onUp);
            window.removeEventListener("pointercancel", onUp);
        };
        window.addEventListener("pointermove", onMove);
        window.addEventListener("pointerup", onUp);
        window.addEventListener("pointercancel", onUp);
    }, []);
}
