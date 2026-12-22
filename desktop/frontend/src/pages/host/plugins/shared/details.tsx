import type { ReactNode } from "react";

import type { DataListItem } from "@/components/DataList";

// What the details of an inventory row are made of.

export function Lines({ lines }: { lines: readonly ReactNode[] }) {
    return (
        <ul className="grid gap-1 font-mono text-xs wrap-anywhere">
            {lines.map((line, i) => (
                <li key={i}>{line}</li>
            ))}
        </ul>
    );
}

// list is an item for a list, left out when it is empty.
export const list = (label: string, lines: readonly ReactNode[] | null): DataListItem[] =>
    lines?.length ? [{ label, value: <Lines lines={lines} /> }] : [];

export const text = (label: string, value: ReactNode): DataListItem[] => (value ? [{ label, value }] : []);
