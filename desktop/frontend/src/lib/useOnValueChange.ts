import { useState } from "react";

/**
 * Calls onChange during the render in which value differs from the one before, which is
 * React's way to reset state when a prop changes. An effect would show the old state first.
 *
 * onChange may only set state of the calling component: React can discard this render, so a
 * fetch or a parent's callback belongs in an effect.
 */
export function useOnValueChange<T>(value: T, onChange: (next: T, prev: T) => void): void {
    const [prev, setPrev] = useState(value);
    if (!Object.is(value, prev)) {
        setPrev(value);
        onChange(value, prev);
    }
}

/**
 * Convenience over useOnValueChange for the common dialog case: run
 * `reset` each time `open` goes false → true, so every opening starts
 * from a clean form.
 */
export function useResetOnOpen(open: boolean, reset: () => void): void {
    useOnValueChange(open, (next) => {
        if (next) reset();
    });
}
