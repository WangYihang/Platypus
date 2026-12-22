import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

export interface DataListItem {
    label: ReactNode;
    value: ReactNode;
}

// DataList is a list of facts: the name on the left, the value on the
// right, a hairline between rows. A missing value reads as a dash.
export default function DataList({ items, className }: { items: DataListItem[]; className?: string }) {
    return (
        <dl className={cn("flex flex-col text-sm", className)}>
            {items.map((item, i) => (
                <div
                    key={i}
                    className="grid grid-cols-[minmax(6rem,9rem)_minmax(0,1fr)] items-baseline gap-4 border-t border-border py-2 first:border-t-0"
                >
                    <dt className="text-text-secondary">{item.label}</dt>
                    <dd className="break-words text-text-primary">{item.value ?? "—"}</dd>
                </div>
            ))}
        </dl>
    );
}
