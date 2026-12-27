import { type ReactNode, useState } from "react";
import { Timer } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import { SIGN } from "./ChangeList";
import type { Item } from "./items";
import { isAfter, type SlowWay } from "./slow";
import { day, type Speaker, tell, tellSlow, type Told, when } from "./words";

interface Props {
    speaker: Speaker;
    /** The last entry of the list. */
    item?: Item;
    /** A way that is slow now. */
    slow?: SlowWay;
    /** If there is none. */
    none: ReactNode;
    now: number;
    onOpen: (item: Item) => void;
}

/** Below the topology: what changed last, and why. It is there without a change,
 *  too: with another height all cards would move. On a phone all of it can be read. */
export default function LatestChange({ speaker, item, slow, none, now, onOpen }: Props) {
    const since = useSince(slow?.host, now);
    return (
        <div role="status" className="flex h-19 items-center border-border px-3 text-sm max-md:border-b md:h-10 md:border-t">
            {slow && !isAfter(item, slow, since) ? (
                <div className="flex min-w-0 gap-2.5 px-1 max-md:items-start md:items-center">
                    <Timer aria-hidden className="mt-0.5 size-3.5 shrink-0 text-warning" />
                    <Words {...tellSlow(speaker, slow)} time={speaker.t("topology:past.now")} />
                </div>
            ) : item ? (
                <Last {...{ speaker, item, now, onOpen }} />
            ) : (
                <p className="text-text-secondary">{none}</p>
            )}
        </div>
    );
}

/** Since when it is this one. */
function useSince(host: string | undefined, now: number): number {
    const [known, setKnown] = useState({ host, at: now });
    if (known.host === host) return known.at;
    setKnown({ host, at: now });
    return now;
}

function Last({ speaker, item, now, onOpen }: Pick<Props, "speaker" | "now" | "onOpen"> & { item: Item }) {
    const told = tell(speaker, item);
    const time = `${now - item.from > 12 * 3_600_000 ? `${day(speaker.t, item.from)} ` : ""}${when(speaker.t, item)}`;
    return (
        <Button
            variant="ghost"
            title={[told.title, ...told.more].join("\n")}
            className="h-auto min-w-0 flex-1 justify-start gap-2.5 px-1 py-1 text-left max-md:py-0 font-normal whitespace-normal has-[>svg]:px-1 max-md:items-start"
            onClick={() => onOpen(item)}
        >
            {SIGN[item.kind]}
            <Words {...told} time={time} />
        </Button>
    );
}

/** Keeps a number and its unit in one line: "24 ms", "2m 5s". */
const tight = (text: string) => text.replace(/(\d[wdhms]?) (?=(?:ms|[KMGT]B|[KMGT]iB|%|毫秒|秒|分钟|小时|天)|\d+[wdhms]\b)/g, "$1\u00a0");

/** On a phone two lines each, with the time in the first one. */
function Words({ title, more, time }: Told & { time: string }) {
    const t = useT();
    return (
        <span className="min-w-0 max-md:block md:flex md:gap-2.5">
            <span className="max-md:line-clamp-2 md:contents">
                <span className="shrink-0 text-text-secondary tabular-nums max-md:mr-2">{time}</span>{" "}
                <span className="md:truncate">{tight(title)}</span>
            </span>
            <span className={cn("text-text-secondary max-md:line-clamp-2 max-md:text-xs md:truncate", more.length === 0 && "hidden")}>{tight(more.join(t("topology:past.stop")))}</span>
        </span>
    );
}
