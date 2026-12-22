import type { ReactNode } from "react";

import { Label } from "@/components/ui/label";
import { cn } from "@/lib/cn";

interface Props {
    label: ReactNode;
    description?: ReactNode;
    // The control. Give it the id in htmlFor so the label names it.
    children: ReactNode;
    htmlFor?: string;
    // No divider below, for the last row of a group.
    borderless?: boolean;
    "data-testid"?: string;
}

// SettingRow is one setting: label and description on the left, control on
// the right; stacked on a phone, where the text has no room beside it.
export default function SettingRow({
    label,
    description,
    children,
    htmlFor,
    borderless = false,
    "data-testid": dataTestid,
}: Props) {
    return (
        <div
            data-testid={dataTestid}
            className={cn(
                "flex flex-col gap-2 py-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4",
                !borderless && "border-b border-border",
            )}
        >
            <div className="min-w-0 flex-1">
                <Label htmlFor={htmlFor} className="font-medium">
                    {label}
                </Label>
                {description && <div className="mt-1 text-xs text-text-muted">{description}</div>}
            </div>
            <div className="shrink-0">{children}</div>
        </div>
    );
}
