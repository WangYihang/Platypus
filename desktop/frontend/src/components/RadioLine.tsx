import type { ReactNode } from "react";
import { RadioGroup } from "radix-ui";

/** One choice of a RadioGroup.Root, on a line of its own. */
export default function RadioLine({ value, children }: { value: string; children: ReactNode }) {
    return (
        <label className="flex min-h-6 cursor-pointer items-center gap-2 text-sm">
            <RadioGroup.Item
                value={value}
                className="size-4 shrink-0 rounded-full border border-border-strong outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 data-[state=checked]:border-text-primary"
            >
                <RadioGroup.Indicator className="flex items-center justify-center after:size-2 after:rounded-full after:bg-text-primary" />
            </RadioGroup.Item>
            {children}
        </label>
    );
}
