import type { ReactNode } from "react";

import { Checkbox } from "@/components/ui/checkbox";

interface Props {
    checked: boolean;
    onChange: (checked: boolean) => void;
    disabled?: boolean;
    children: ReactNode;
    "data-testid"?: string;
    "aria-describedby"?: string;
}

// CheckboxLabel is a checkbox with its text, one click target.
export default function CheckboxLabel({ checked, onChange, disabled, children, ...rest }: Props) {
    return (
        <label className="inline-flex min-h-6 items-center gap-2 text-sm text-text-secondary has-enabled:cursor-pointer">
            <Checkbox
                checked={checked}
                onCheckedChange={(v) => onChange(v === true)}
                disabled={disabled}
                {...rest}
            />
            {children}
        </label>
    );
}
