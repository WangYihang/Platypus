import { ArrowDown } from "lucide-react";
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import { formatBytes } from "@/lib/format";
import { type Line, SIGN, lineDay, lineTime } from "@/preparation/log";
import StateSign, { SIGN_COLOR } from "@/components/StateSign";
import { lasted, nameOf } from "@/preparation/words";
import { useT } from "@/i18n";

const ROW =
    "grid grid-cols-[5.5rem_minmax(0,1fr)_4.5rem] gap-x-4 sm:grid-cols-[5.5rem_6rem_minmax(0,1fr)_5rem_4.5rem] lg:grid-cols-[5.5rem_6rem_minmax(0,1fr)_minmax(0,1fr)_5rem_4.5rem]";
// Below the text of the row.
const BELOW = "grid gap-0.5 pt-0.5 wrap-anywhere max-sm:pl-[6.5rem] sm:pl-[13.5rem]";

interface Props {
    lines: readonly Line[];
    label: string;
    /** All lines are of one plugin, which is not named again. */
    single?: boolean;
    /** Begins at this time, instead of at the end. */
    from?: number;
    /** What is said below the lines. */
    note?: ReactNode;
}

/** LogLines are the lines of a log over the whole width. It stays at the end
 *  while lines come, unless the reader scrolled up. */
export default function LogLines({ lines, label, single = false, from, note }: Props) {
    const t = useT();
    const box = useRef<HTMLDivElement>(null);
    const [follows, setFollows] = useState(from === undefined);
    useLayoutEffect(() => {
        if (box.current && follows) box.current.scrollTop = box.current.scrollHeight;
    });
    useLayoutEffect(() => {
        if (from !== undefined) box.current?.querySelector("[data-from]")?.scrollIntoView({ block: "start" });
    }, [from]);
    // The day only where the time alone would mislead.
    const [today] = useState(() => lineDay(Date.now()));
    const dated = lines.some((l) => lineDay(l.at) !== today);
    const begin = from === undefined ? -1 : lines.findIndex((l) => l.at >= from);
    return (
        <div className="relative min-h-0 flex-1 border-t border-border bg-main">
            <div
                ref={box}
                role="log"
                aria-live="off"
                aria-label={label}
                // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- to scroll it by key
                tabIndex={0}
                className="size-full overflow-y-auto py-2 font-mono text-xs focus-visible:-outline-offset-2"
                onScroll={(e) => {
                    const { scrollHeight, scrollTop, clientHeight } = e.currentTarget;
                    setFollows(scrollHeight - scrollTop - clientHeight < 24);
                }}
            >
                {lines.map((l, i) => {
                    const day = lineDay(l.at);
                    return (
                        <div key={i} data-from={i === begin ? "" : undefined}>
                            {dated && (i === 0 || lineDay(lines[i - 1]!.at) !== day) && <div className="px-4 pt-2 pb-1 text-text-muted md:px-8">{day}</div>}
                            <Row line={l} single={single} />
                        </div>
                    );
                })}
                {note && <p className="px-4 pt-2 font-sans text-text-muted md:px-8">{note}</p>}
            </div>
            {!follows && (
                <Button size="xs" variant="outline" className="absolute right-6 bottom-3 bg-rail" onClick={() => setFollows(true)}>
                    <ArrowDown />
                    {t("hostLog:toEnd")}
                </Button>
            )}
        </div>
    );
}

const NAME = "truncate text-text-primary max-sm:order-last max-sm:col-span-2 max-sm:col-start-2 max-sm:pl-5";

function Row({ line: l, single }: { line: Line; single: boolean }) {
    const t = useT();
    const sign = SIGN[l.step];
    return (
        <div data-line className="px-4 py-0.5 hover:bg-surface md:px-8">
            <div className={ROW}>
                <time dateTime={new Date(l.at).toISOString()} className="text-text-muted">
                    {lineTime(l.at)}
                </time>
                <span className={cn("flex items-center gap-1.5 whitespace-nowrap", SIGN_COLOR[sign])}>
                    <StateSign state={sign} />
                    {t(`hostLog:step.${l.step}`)}
                </span>
                {l.text ? <span className={cn(NAME, "wrap-anywhere whitespace-pre-wrap sm:col-[3/-1]")}>{l.text}</span> : <Done line={l} single={single} />}
            </div>
            {l.reason && (
                <div className={BELOW}>
                    <span className="text-text-primary">{l.reason}</span>
                    <span className="text-text-muted">{l.detail}</span>
                </div>
            )}
        </div>
    );
}

/** What was done with a plugin, as cells of the row. */
function Done({ line: { plugin, bytes, ms }, single }: { line: Line; single: boolean }) {
    const t = useT();
    return (
        <>
            <span className={cn(NAME, !plugin && "max-sm:hidden")}>
                {plugin && (
                    <>
                        {!single && nameOf(plugin.id)}
                        <span className={cn("text-text-muted", !single && "ml-2")}>{plugin.version}</span>
                    </>
                )}
            </span>
            <span className="truncate text-text-secondary max-lg:hidden">{plugin && !single && t(`prepare:group.${plugin.group}`)}</span>
            <span className="text-right text-text-secondary max-sm:hidden">{!!bytes && formatBytes(bytes)}</span>
            <span className="text-right text-text-secondary">{ms !== undefined && lasted(ms)}</span>
        </>
    );
}
