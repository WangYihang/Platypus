import { ClipboardPaste, Keyboard } from "lucide-react";

import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import type { Shown } from "./keys";

/** KeyStrip shows what is typed at the lower edge of what plays, and by whom if there are several. */
export default function KeyStrip({ shown, by, className }: { shown: Shown[]; by?: string; className?: string }) {
    const t = useT();
    return (
        <div data-testid="key-strip" className={cn("pointer-events-none absolute inset-x-2 bottom-3 flex flex-wrap items-end justify-center gap-2", className)}>
            {by !== undefined && shown.length > 0 && (
                <span
                    style={{ opacity: Math.max(...shown.map((s) => s.opacity)) }}
                    className="flex max-w-full items-center gap-2 self-stretch rounded-lg border border-border-strong bg-popover px-3 text-sm text-text-secondary shadow-lg"
                >
                    <Keyboard className="size-4 shrink-0" />
                    <span className="truncate">{by}</span>
                </span>
            )}
            {shown.map(({ id, kind, text, count, opacity }) => (
                <span
                    key={id}
                    style={{ opacity }}
                    className={cn(
                        "flex max-w-full items-center gap-2 rounded-lg border border-border-strong bg-popover px-3 py-1.5 text-lg whitespace-pre text-text-primary shadow-lg",
                        kind !== "word" && "font-semibold",
                    )}
                >
                    {kind === "paste" && <ClipboardPaste className="size-4 shrink-0" aria-label={t("recordings:playback.pasted")} />}
                    <span className="truncate">{text}</span>
                    {count > 1 && <span className="text-sm text-text-secondary">×{count}</span>}
                </span>
            ))}
        </div>
    );
}
