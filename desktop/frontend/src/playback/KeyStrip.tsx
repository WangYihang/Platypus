import { ClipboardPaste } from "lucide-react";

import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import type { Shown } from "./keys";

/** KeyStrip shows what is typed at the lower edge of what plays. */
export default function KeyStrip({ shown, className }: { shown: Shown[]; className?: string }) {
    const t = useT();
    return (
        <div data-testid="key-strip" className={cn("pointer-events-none absolute inset-x-2 bottom-3 flex flex-wrap items-end justify-center gap-2", className)}>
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
