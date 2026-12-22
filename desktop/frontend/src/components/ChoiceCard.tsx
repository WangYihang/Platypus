import type { ReactNode } from "react";
import { RadioGroup } from "radix-ui";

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
    onClick?: () => void;
}

// ChoiceCard is a boxed button with a title and a few lines about what it
// does: presets, catalog entries, shortcuts. For one choice out of several
// see ChoiceGroup.
export default function ChoiceCard({ selected, disabled, onClick, ...content }: Props) {
    return (
        <button
            type="button"
            aria-pressed={selected}
            disabled={disabled}
            onClick={onClick}
            className={cardClass(selected)}
        >
            <CardContent {...content} />
        </button>
    );
}

// The border of the selected card is not for hover to change.
const cardClass = (selected?: boolean) =>
    cn(
        "flex w-full items-start gap-3 rounded-lg border p-3 text-left text-sm outline-none enabled:cursor-pointer enabled:hover:bg-surface-hover focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50",
        selected ? "border-text-primary" : "border-border enabled:hover:border-border-strong",
    );

function CardContent({ icon, title, badge, children }: Pick<Props, "icon" | "title" | "badge" | "children">) {
    return (
        <>
            {icon}
            <span className="grid min-w-0 flex-1 gap-1">
                <span className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 font-semibold">{title}</span>
                    {badge}
                </span>
                {children && <span className="grid gap-1 text-xs text-text-secondary">{children}</span>}
            </span>
        </>
    );
}

export interface Choice extends Pick<Props, "title" | "badge" | "children" | "disabled"> {
    value: string;
}

interface GroupProps {
    // What is chosen, for screen readers.
    label: string;
    choices: readonly Choice[];
    value: string;
    onChange: (value: string) => void;
    className?: string;
}

// ChoiceGroup is one choice out of a few cards: a radio group, so the
// arrow keys move between them.
export function ChoiceGroup({ label, choices, value, onChange, className }: GroupProps) {
    return (
        <RadioGroup.Root aria-label={label} value={value} onValueChange={onChange} className={cn("grid gap-2", className)}>
            {choices.map(({ value: id, disabled, ...content }) => (
                <RadioGroup.Item key={id} value={id} disabled={disabled} className={cardClass(id === value)}>
                    <CardContent {...content} />
                </RadioGroup.Item>
            ))}
        </RadioGroup.Root>
    );
}
