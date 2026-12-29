import { ChevronRight } from "lucide-react";
import { type ReactNode, useState } from "react";

// Disclosure is a bordered row that opens to show more. Without children
// it is the same row with nothing to open.
export default function Disclosure({
    summary,
    arrow = "start",
    children,
}: {
    summary: ReactNode;
    // The side the arrow is on: before a list entry, after a panel's title.
    arrow?: "start" | "end";
    children?: ReactNode;
}) {
    const [open, setOpen] = useState(false);
    const chevron = <ChevronRight className={`size-3.5 shrink-0 transition-transform ${open ? "rotate-90" : ""}`} />;
    const row = "flex min-h-9 w-full flex-wrap items-center gap-2 px-3 py-2 text-left text-sm";
    return (
        <div className="min-w-0 overflow-clip rounded-md border border-border">
            {children ? (
                <button
                    type="button"
                    aria-expanded={open}
                    onClick={() => setOpen((v) => !v)}
                    className={`${row} cursor-pointer outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset`}
                >
                    {arrow === "start" && chevron}
                    {arrow === "end" ? <span className="flex flex-1 flex-wrap items-center gap-2">{summary}</span> : summary}
                    {arrow === "end" && chevron}
                </button>
            ) : (
                <div className={`${row} pl-8.5`}>{summary}</div>
            )}
            {open && children && (
                <div className="flex flex-col gap-3 border-t border-border p-3 text-xs text-text-secondary">
                    {children}
                </div>
            )}
        </div>
    );
}
