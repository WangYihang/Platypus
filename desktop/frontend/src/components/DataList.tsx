import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

export interface DataListItem {
    label: string;
    value: ReactNode;
}

// DataList is a list of facts: the name on the left, the value on the
// right, a hairline between rows. A missing value reads as a dash.
export default function DataList({ items, className }: { items: DataListItem[]; className?: string }) {
    // A row that comes or goes leaves the others as they are, with an open dialog.
    const seen = new Map<string, number>();
    const keyOf = (label: string) => {
        const nth = (seen.get(label) ?? 0) + 1;
        seen.set(label, nth);
        return `${nth} ${label}`;
    };
    return (
        <dl className={cn("flex flex-col text-sm", className)}>
            {items.map((item) => (
                <div
                    key={keyOf(item.label)}
                    className="grid grid-cols-[minmax(6rem,8rem)_minmax(0,1fr)] items-baseline gap-4 border-t border-border py-2 first:border-t-0"
                >
                    <dt className="text-text-secondary">{item.label}</dt>
                    <dd className="break-words text-text-primary">{item.value ?? "—"}</dd>
                </div>
            ))}
        </dl>
    );
}
