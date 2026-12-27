import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import { SIGN } from "./ChangeList";
import type { Item } from "./items";
import { day, type Speaker, tell, when } from "./words";

interface Props {
    speaker: Speaker;
    /** The last entry of the list. */
    item?: Item;
    /** If there is none. */
    none: ReactNode;
    now: number;
    onOpen: (item: Item) => void;
}

/** Below the topology: what changed last, and why. It is there without a change,
 *  too: with another height all cards would move. */
export default function LatestChange({ speaker, item, none, now, onOpen }: Props) {
    return (
        <div role="status" className="flex h-13 shrink-0 items-center border-border px-3 text-sm max-md:border-b md:h-10 md:border-t">
            {item ? <Told {...{ speaker, item, now, onOpen }} /> : <p className="text-text-secondary">{none}</p>}
        </div>
    );
}

function Told({ speaker, item, now, onOpen }: Pick<Props, "speaker" | "now" | "onOpen"> & { item: Item }) {
    const t = useT();
    const { title, more } = tell(speaker, item);
    const time = `${now - item.from > 12 * 3_600_000 ? `${day(t, item.from)} ` : ""}${when(t, item)}`;
    return (
        <Button
            variant="ghost"
            title={[title, ...more].join("\n")}
            className="h-auto min-w-0 flex-1 justify-start gap-2.5 px-1 py-1 text-left font-normal has-[>svg]:px-1"
            onClick={() => onOpen(item)}
        >
            {SIGN[item.kind]}
            <span className="shrink-0 text-text-secondary tabular-nums">{time}</span>
            <span className="flex min-w-0 max-md:flex-col md:gap-3">
                <span className="truncate">{title}</span>
                <span className={cn("truncate text-text-secondary max-md:text-xs", more.length === 0 && "hidden")}>{more.join(t("topology:past.stop"))}</span>
            </span>
        </Button>
    );
}
