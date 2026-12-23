import type { SyntheticEvent, TouchEvent, WheelEvent } from "react";

const oneFinger = (e: TouchEvent) => e.touches.length === 1 && e.stopPropagation();

/** The handlers of a box around a HostGraph in a page that scrolls: the wheel
 *  zooms the graph only with ctrl or cmd, and one finger scrolls the page.
 *  The graph would keep both for itself. */
export const scrollPast = {
    onWheelCapture: (e: WheelEvent) => !(e.ctrlKey || e.metaKey) && e.stopPropagation(),
    onTouchStartCapture: oneFinger,
    onTouchMoveCapture: oneFinger,
} satisfies Record<string, (e: SyntheticEvent & WheelEvent & TouchEvent) => unknown>;
