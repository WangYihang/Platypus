import type { ReactNode } from "react";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

interface Props<V extends string> {
    label: string;
    value: V;
    onChange: (value: V) => void;
    options: readonly { value: V; label: string }[];
    hint?: ReactNode;
    /** What the choice needs, such as a time. */
    children?: ReactNode;
}

// Choices is a question of a form with a few short answers, one of them on.
export default function Choices<V extends string>({ label, value, onChange, options, hint, children }: Props<V>) {
    return (
        <fieldset className="grid gap-2 text-sm">
            <legend className="mb-1.5 font-medium">{label}</legend>
            <ToggleGroup
                type="single"
                variant="outline"
                size="sm"
                spacing={2}
                aria-label={label}
                className="flex-wrap"
                value={value}
                // Another click on the one that is on would clear it.
                onValueChange={(v) => v && onChange(v as V)}
            >
                {options.map((o) => (
                    <ToggleGroupItem key={o.value} value={o.value}>
                        {o.label}
                    </ToggleGroupItem>
                ))}
            </ToggleGroup>
            {children}
            {hint && <p className="text-xs text-text-muted">{hint}</p>}
        </fieldset>
    );
}
