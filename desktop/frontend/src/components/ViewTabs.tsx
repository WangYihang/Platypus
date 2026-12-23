import { useEffect, useRef } from "react";

import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";

interface Props<V extends string> {
    value: V;
    onChange: (value: V) => void;
    options: readonly { value: V; label: string }[];
    /** Each view is a page: the arrow keys only move the focus, and Enter
     *  opens. Otherwise a click, which also focuses, would open it twice
     *  before the router has moved. */
    pages?: boolean;
    "data-testid"?: string;
}

/** The row's own border and padding. */
const EDGE = 3;

// ViewTabs switches between the views of one page or panel. The caller
// renders the view itself. On a phone the row scrolls, and the chosen tab
// is scrolled into view.
export default function ViewTabs<V extends string>({ value, onChange, options, pages, ...rest }: Props<V>) {
    const list = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const row = list.current!;
        const tab = row.querySelector("[data-state=active]");
        if (!tab) return;
        // Not scrollIntoView: it would scroll the page to the tabs too.
        const [r, t] = [row.getBoundingClientRect(), tab.getBoundingClientRect()];
        row.scrollLeft += Math.max(t.right + EDGE - r.right, 0) || Math.min(t.left - EDGE - r.left, 0);
    }, [value]);
    return (
        <Tabs
            className="max-w-full"
            value={value}
            onValueChange={(v) => onChange(v as V)}
            activationMode={pages ? "manual" : "automatic"}
        >
            <TabsList ref={list} className="h-8" {...rest}>
                {options.map((o) => (
                    <TabsTrigger key={o.value} value={o.value}>
                        {o.label}
                    </TabsTrigger>
                ))}
            </TabsList>
        </Tabs>
    );
}
