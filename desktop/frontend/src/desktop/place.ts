/** How large a pixel of a desktop is, and where its first one is. */
export interface Place {
    scale: number;
    left: number;
    top: number;
}

/** Where the picture is in its element, in the middle of its canvas. */
export function placeOf(element: HTMLElement): Place {
    const canvas = element.querySelector("canvas");
    if (!canvas?.width) return { scale: 1, left: 0, top: 0 };
    const outer = element.getBoundingClientRect();
    const inner = canvas.getBoundingClientRect();
    const scale = Math.min(inner.width / canvas.width, inner.height / canvas.height);
    return {
        scale,
        left: inner.left - outer.left + (inner.width - canvas.width * scale) / 2,
        top: inner.top - outer.top + (inner.height - canvas.height * scale) / 2,
    };
}
