import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

interface Props {
    icon?: ReactNode;
    title: ReactNode;
    // Badges or a version at the right of the title.
    badge?: ReactNode;
    children?: ReactNode;
    // Set for a choice that stays marked, left out for one that acts at once.
    selected?: boolean;
    disabled?: boolean;
    onClick: () => void;
}

// ChoiceCard is a boxed button with a title and a few lines about what it
// does: presets, catalog entries, shortcuts.
export default function ChoiceCard({ icon, title, badge, children, selected, disabled, onClick }: Props) {
    return (
        <button
            type="button"
            aria-pressed={selected}
            disabled={disabled}
            onClick={onClick}
            className={cn(
                "flex w-full items-start gap-3 rounded-lg border border-border p-3 text-left text-sm outline-none enabled:cursor-pointer enabled:hover:border-border-strong enabled:hover:bg-surface-hover focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50",
                selected && "border-text-primary",
            )}
        >
            {icon}
            <span className="grid min-w-0 flex-1 gap-1">
                <span className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 font-semibold">{title}</span>
                    {badge}
                </span>
                {children && <span className="grid gap-1 text-xs text-text-secondary">{children}</span>}
            </span>
        </button>
    );
}
