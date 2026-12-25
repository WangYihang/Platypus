import { type KeyboardEvent, type ReactNode, useEffect, useLayoutEffect, useRef } from "react";

interface Props {
    label: string;
    /** What the panel shows now. */
    step: string;
    /** Whether this step asks something, and so takes the keyboard. */
    asks?: boolean;
    /** Escape and Ctrl+C. */
    onCancel: () => void;
    /** Takes the keyboard back at the end, if the panel had it. */
    onLeave: () => void;
    children: ReactNode;
}

/** A panel over the corner of a terminal or a desktop. */
export default function CornerPanel({ label, step, asks = true, onCancel, onLeave, children }: Props) {
    const panel = useRef<HTMLDivElement | null>(null);
    const leave = useRef(onLeave);
    useLayoutEffect(() => {
        leave.current = onLeave;
    });

    // The panel takes the keyboard from what is below it, not from another
    // part of the page, and keeps it when a button goes away. No button
    // has the focus at first: keys typed ahead must not accept a file.
    useEffect(() => {
        const el = panel.current;
        const active = document.activeElement;
        const lost = active === document.body;
        if (asks) {
            if (lost || el?.parentElement?.parentElement?.contains(active)) el?.focus();
        } else if (lost) leave.current();
        // A new step may have taken the button with the focus away.
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [step, asks]);

    // A layout effect ends while the panel is still in the page.
    useLayoutEffect(() => {
        const el = panel.current;
        return () => {
            if (el?.contains(document.activeElement)) leave.current();
        };
    }, []);

    const onKeyDown = (e: KeyboardEvent) => {
        const ctrlC = e.ctrlKey && e.key === "c" && !window.getSelection()?.toString();
        if (e.key !== "Escape" && !ctrlC) return;
        e.preventDefault();
        e.stopPropagation();
        onCancel();
    };

    return (
        // At the top, but where it is higher than what it is over, it grows up from the bottom.
        <div className="pointer-events-none absolute right-2 bottom-2 z-10 min-h-[calc(100%-1rem)] w-80 max-w-[calc(100%-1rem)]">
            <div
                ref={panel}
                role="dialog"
                aria-label={label}
                tabIndex={-1}
                onKeyDown={onKeyDown}
                className="pointer-events-auto flex max-h-[80vh] flex-col gap-3 overflow-y-auto rounded-md border border-border bg-popover p-3 text-sm text-popover-foreground shadow-md outline-none focus-visible:border-ring"
            >
                {children}
            </div>
        </div>
    );
}
