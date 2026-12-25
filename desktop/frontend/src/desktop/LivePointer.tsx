import { type RefObject, useEffect, useState } from "react";

import type { Pointer } from "@/share/owner";

import PointerMark from "./PointerMark";
import { type Place, placeOf } from "./place";

/** Where the pointer of somebody else is now, over the picture in the element of screen. */
export default function LivePointer({ screen, pointer, name }: { screen: RefObject<HTMLElement | null>; pointer: Pointer; name: string }) {
    const [shown, setShown] = useState<Place & Pointer>();
    useEffect(() => {
        const at = screen.current;
        if (!at) return;
        const show = () => setShown({ ...placeOf(at), ...pointer });
        // Also fires at once. noVNC fits its picture first.
        const resized = new ResizeObserver(() => requestAnimationFrame(show));
        resized.observe(at);
        return () => resized.disconnect();
    }, [screen, pointer]);
    if (!shown) return null;
    const { x, y, scale, left, top } = shown;
    return <PointerMark events={[{ ms: 0, x, y, buttons: 0 }]} ms={0} speed={1} name={name} scale={scale} left={left} top={top} />;
}
