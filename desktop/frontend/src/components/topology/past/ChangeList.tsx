import { type ReactNode, useEffect, useRef } from "react";
import { ChevronDown, ChevronRight, Plus, Power, Shuffle, Undo2, Unplug } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import type { Item } from "./items";
import type { Change, Kind } from "./model";
import { clock, type Speaker, tell, tellOne, when } from "./words";

/** What kind of change it is, in the color of the bar. */
export const SIGN: Record<Kind, ReactNode> = {
    lost: <Unplug aria-hidden className="mt-0.5 size-3.5 shrink-0 text-danger" />,
    back: <Undo2 aria-hidden className="mt-0.5 size-3.5 shrink-0 text-success" />,
    moved: <Shuffle aria-hidden className="mt-0.5 size-3.5 shrink-0" />,
    stop: <Power aria-hidden className="mt-0.5 size-3.5 shrink-0 text-text-secondary" />,
    new: <Plus aria-hidden className="mt-0.5 size-3.5 shrink-0" />,
};
const ROW = "h-auto w-full items-start justify-start rounded-none text-left font-normal whitespace-normal focus-visible:ring-inset";

interface Props {
    speaker: Speaker;
    /** Those of the window, the oldest first. */
    items: readonly Item[];
    /** The last one up to the chosen time. */
    current?: Item;
    /** The chosen time. */
    t?: number;
    open?: string;
    chosen?: string;
    title: string;
    /** That some hosts changed too often to list all of it, in words. */
    cut?: string;
    /** There are too many to list them. */
    tooMany: boolean;
    className?: string;
    onOpen: (item: Item) => void;
    onHost: (change: Change) => void;
}

/** What changed, in words, the newest first. */
export default function ChangeList({ speaker, items, current, t: at, open, chosen, title, cut, tooMany, className, onOpen, onHost }: Props) {
    const t = useT();
    const list = useRef<HTMLUListElement>(null);
    const here = useRef<HTMLLIElement>(null);
    useEffect(() => {
        if (current) keepInSight(list.current!, here.current, open === current.id ? chosen : undefined);
    }, [current, open, chosen]);
    return (
        <section aria-label={title} className={cn("flex flex-col border-border", className)}>
            <h2 className="border-b border-border px-3 py-2 text-sm font-medium">{title}</h2>
            {cut && <p className="border-b border-border px-3 py-2 text-xs text-text-secondary">{cut}</p>}
            <ul ref={list} className="relative min-h-0 flex-1 overflow-y-auto">
                {items.length === 0 && <li className="px-3 py-3 text-sm text-text-secondary">{t(tooMany ? "topology:past.tooMany" : "topology:past.none")}</li>}
                {items.toReversed().map((item) => (
                    <li key={item.id} ref={current === item ? here : undefined} className="border-b border-border">
                        <Entry speaker={speaker} item={item} later={at !== undefined && item.from > at} on={current === item} open={open === item.id} onOpen={onOpen} />
                        {open === item.id && item.changes.length > 1 && (
                            <ul className="border-t border-border bg-main py-1">
                                {item.changes.map((c) => (
                                    <li key={`${c.host} ${c.at}`}>
                                        <Button
                                            variant="ghost"
                                            aria-current={chosen === c.host || undefined}
                                            className={cn(ROW, "flex-col gap-0 py-1.5 pr-3 pl-9 text-xs text-text-secondary", chosen === c.host && "bg-surface-hover")}
                                            onClick={() => onHost(c)}
                                        >
                                            <span className="flex gap-2 text-text-primary">
                                                <span className="tabular-nums">{clock(c.at)}</span>
                                                <span className="truncate font-medium">{speaker.nameOf(c.host)}</span>
                                            </span>
                                            {tellOne(speaker, c, item)}
                                        </Button>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </li>
                ))}
            </ul>
        </section>
    );
}

function Entry({ speaker, item, later, on, open, onOpen }: { speaker: Speaker; item: Item; /** After the chosen time. */ later: boolean; on: boolean; open: boolean; onOpen: Props["onOpen"] }) {
    const { title, more } = tell(speaker, item);
    const many = item.changes.length > 1;
    const Arrow = open ? ChevronDown : ChevronRight;
    return (
        <Button
            variant="ghost"
            aria-current={on || undefined}
            aria-expanded={many ? open : undefined}
            className={cn(ROW, "gap-2.5 border-l-2 border-transparent py-2.5 pr-3 pl-2.5 has-[>svg]:pr-3 has-[>svg]:pl-2.5", on && "border-text-primary bg-surface", many && open && "sticky top-0 z-10 bg-surface")}
            onClick={() => onOpen(item)}
        >
            <span className={cn("shrink-0", later && "opacity-50")}>{SIGN[item.kind]}</span>
            <span className="min-w-0 flex-1">
                <span className="flex justify-between text-xs text-text-secondary tabular-nums">
                    {when(speaker.t, item)}
                    {many && <Arrow aria-hidden className="size-3.5" />}
                </span>
                <span className={cn("block break-words", later ? "text-text-secondary" : "text-text-primary")}>{title}</span>
                {more.map((m) => (
                    <span key={m} className="mt-0.5 block text-xs text-text-secondary">
                        {m}
                    </span>
                ))}
            </span>
        </Button>
    );
}

/** Scrolls the list, and not the page as scrollIntoView does. */
function keepInSight(list: HTMLUListElement, li: HTMLLIElement | null, chosen: string | undefined) {
    if (!li) return;
    const { clientHeight: high, scrollTop: from } = list;
    const [top, bottom] = [li.offsetTop, li.offsetTop + Math.min(li.offsetHeight, high)];
    if (top < from) list.scrollTop = top;
    else if (bottom > from + high) list.scrollTop = bottom - high;
    // The chosen host is below the entry, whose head stays at the top.
    const row = chosen && li.querySelector<HTMLElement>("ul [aria-current=true]");
    if (!row) return;
    const head = li.querySelector("button")!.offsetHeight;
    const at = row.getBoundingClientRect().top - list.getBoundingClientRect().top;
    if (at < head || at + row.offsetHeight > high) list.scrollTop += at - high / 2;
}
