import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useShownTab } from "@/lib/shownTab";

interface Props<V extends string> {
    value: V;
    onChange: (value: V) => void;
    options: readonly { value: V; label: string; title?: string }[];
    /** Each view is a page: the arrow keys only move the focus, and Enter
     *  opens. Otherwise a click, which also focuses, would open it twice
     *  before the router has moved. */
    pages?: boolean;
    "data-testid"?: string;
}

// ViewTabs switches between the views of one page or panel. The caller
// renders the view itself. On a phone the row scrolls, and the chosen tab
// is scrolled into view.
export default function ViewTabs<V extends string>({ value, onChange, options, pages, ...rest }: Props<V>) {
    const list = useShownTab<HTMLDivElement>(value);
    return (
        <Tabs
            className="max-w-full"
            value={value}
            onValueChange={(v) => onChange(v as V)}
            activationMode={pages ? "manual" : "automatic"}
        >
            <TabsList ref={list} className="h-8" {...rest}>
                {options.map((o) => (
                    // The view is not a panel of these tabs.
                    <TabsTrigger key={o.value} value={o.value} title={o.title} aria-controls={undefined}>
                        {o.label}
                    </TabsTrigger>
                ))}
            </TabsList>
        </Tabs>
    );
}
