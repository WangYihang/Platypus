import { CircleAlert, CircleCheck, Download, Info, type LucideIcon, RotateCw, TriangleAlert } from "lucide-react";

import { Spinner } from "@/components/ui/spinner";
import { cn } from "@/lib/cn";

/** The states of a preparation and the levels of a log. */
export type Sign = "done" | "running" | "failed" | "again" | "received" | "waiting" | "none" | "warn" | "error" | "note";

/** The word of a state has the colour of its sign: those of the results of a task. */
export const SIGN_COLOR: Record<Sign, string> = {
    done: "text-success",
    running: "text-info",
    failed: "text-danger",
    again: "text-warning",
    received: "text-text-secondary",
    waiting: "text-text-muted",
    none: "text-text-secondary",
    warn: "text-warning",
    error: "text-danger",
    note: "text-text-secondary",
};

const ICONS: Partial<Record<Sign, LucideIcon>> = {
    done: CircleCheck,
    failed: TriangleAlert,
    again: RotateCw,
    received: Download,
    warn: TriangleAlert,
    error: CircleAlert,
    note: Info,
};

/** StateSign goes with the word of a state, never without. */
export default function StateSign({ state, className }: { state: Sign; className?: string }) {
    const look = cn("size-3.5 shrink-0", SIGN_COLOR[state], className);
    const Icon = ICONS[state];
    if (Icon) return <Icon aria-hidden className={look} />;
    if (state === "running") return <Spinner className={cn(look, "motion-reduce:animate-none")} />;
    if (state === "waiting") return <span aria-hidden className={cn("block size-2.5 shrink-0 rounded-full border-[1.5px] border-text-muted", className)} />;
    return <span aria-hidden className={look} />;
}
