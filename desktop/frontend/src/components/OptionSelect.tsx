import type { ComponentProps, ReactNode } from "react";

import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";

export interface SelectOption {
    value: string;
    label: ReactNode;
}

interface Props extends Omit<ComponentProps<typeof SelectTrigger>, "value" | "onChange" | "children"> {
    value: string;
    onChange: (value: string) => void;
    options: readonly (string | SelectOption)[];
    placeholder?: string;
}

// Radix keeps "" for "nothing chosen", so an option with an empty value
// ("All") travels under another name.
const EMPTY = "__empty__";

// OptionSelect is a dropdown over a list of options; other props go to the
// trigger. `ui/select` is for menus with groups or separators.
export default function OptionSelect({ value, onChange, options, placeholder, disabled, ...trigger }: Props) {
    const t = useT();
    const items = options.map((o) => (typeof o === "string" ? { value: o, label: o } : o));
    const hasEmpty = items.some((o) => o.value === "");
    return (
        <Select
            value={value === "" && hasEmpty ? EMPTY : value}
            onValueChange={(v) => onChange(v === EMPTY ? "" : v)}
            disabled={disabled}
        >
            <SelectTrigger {...trigger}>
                <SelectValue placeholder={placeholder} />
            </SelectTrigger>
            <SelectContent>
                {items.length === 0 && (
                    <div className="px-2 py-1.5 text-xs text-text-muted">{t("common:nothingToChoose")}</div>
                )}
                {items.map((o) => (
                    <SelectItem key={o.value} value={o.value === "" ? EMPTY : o.value}>
                        {o.label}
                    </SelectItem>
                ))}
            </SelectContent>
        </Select>
    );
}
