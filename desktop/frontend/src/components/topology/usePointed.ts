import { useEffect, useRef, useState } from "react";

import { useMediaQuery } from "@/lib/useMediaQuery";

/** So long the pointer rests on a host before the others go dim: it may only pass. */
const REST_MS = 120;

/** The host below the pointer; none for a finger, which never leaves one. */
export function usePointed() {
    const hovers = useMediaQuery("(hover: hover)");
    const [pointed, setPointed] = useState<string>();
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
    useEffect(() => () => clearTimeout(timer.current), []);
    const point = (id?: string) => {
        if (!hovers) return;
        clearTimeout(timer.current);
        if (id === undefined) setPointed(undefined);
        else timer.current = setTimeout(() => setPointed(id), REST_MS);
    };
    return [pointed, point] as const;
}
