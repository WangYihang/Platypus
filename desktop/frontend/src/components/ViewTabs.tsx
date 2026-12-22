import { useEffect, useRef } from "react";

import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";

interface Props<V extends string> {
    value: V;
    onChange: (value: V) => void;
    options: readonly { value: V; label: string }[];
    "data-testid"?: string;
}

// ViewTabs switches between the views of one page or panel. The caller
// renders the view itself. On a phone the row scrolls, and the chosen tab
// is scrolled into view.
export default function ViewTabs<V extends string>({ value, onChange, options, ...rest }: Props<V>) {
    const list = useRef<HTMLDivElement>(null);
    useEffect(() => {
        list.current?.querySelector("[data-state=active]")?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    }, [value]);
    return (
        <Tabs className="max-w-full" value={value} onValueChange={(v) => onChange(v as V)}>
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
