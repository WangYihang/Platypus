import { useEffect, useState } from "react";

// useDebouncedValue returns value once it has stopped changing for
// delayMs. When immediate(value) is true the value goes through at
// once, e.g. so clearing a search box shows everything without waiting.
export function useDebouncedValue<T>(value: T, delayMs: number, immediate?: (v: T) => boolean): T {
    const [settled, setSettled] = useState(value);
    useEffect(() => {
        // A timer is the external system this effect synchronises with.
        const id = window.setTimeout(() => setSettled(value), immediate?.(value) ? 0 : delayMs);
        return () => window.clearTimeout(id);
    }, [value, delayMs, immediate]);
    return settled;
}
