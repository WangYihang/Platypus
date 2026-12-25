import { type ReactNode, useMemo } from "react";
import { History, List } from "lucide-react";

import InlineError from "@/components/InlineError";
import ChangeList from "@/components/topology/past/ChangeList";
import PastPicture from "@/components/topology/past/PastPicture";
import type { Window } from "@/components/topology/past/spans";
import TimeBar from "@/components/topology/past/TimeBar";
import { actionsOf, useEscape, usePast } from "@/components/topology/past/usePast";
import { usePastFacts } from "@/components/topology/past/usePastFacts";
import { clock, day } from "@/components/topology/past/words";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import type { Project } from "@/lib/api";
import { cn } from "@/lib/cn";
import { fromNow } from "@/lib/time";
import { useIsPhone, useMediaQuery } from "@/lib/useMediaQuery";
import { useTopology } from "@/pages/hooks/useTopology";
import { useTopologyHistory } from "@/pages/hooks/useTopologyHistory";

import HostTopology from "./HostTopology";

/** The topology of now, with a bar to look at that of the past, and a list of
 *  what changed. */
export default function TopologyWithHistory({ project }: { project: Pick<Project, "id" | "slug"> }) {
    const t = useT();
    const phone = useIsPhone();
    const still = useMediaQuery("(prefers-reduced-motion: reduce)");
    const shown = usePast(still);
    const { past, span, listed, open, chosen, player } = shown;

    const { data: snapshot, dataUpdatedAt } = useTopology(project.id);
    const ahead = snapshot?.generated_at ? Date.parse(snapshot.generated_at) - dataUpdatedAt : 0;
    const { data: history, error, refetch } = useTopologyHistory(project.id, span, past?.window, ahead);
    const facts = usePastFacts(snapshot, history);
    const live = useMemo((): Window | undefined => history && { from: Date.parse(history.from), to: Date.parse(history.to) }, [history]);

    if (!live || facts.links.size === 0) {
        return (
            <div className="flex size-full flex-col">
                <div className="min-h-0 flex-1">
                    <HostTopology project={project} was={facts.was} />
                </div>
                <InlineError error={error} onRetry={refetch} className="m-3" />
            </div>
        );
    }
    const window = past?.window ?? live;
    const at = past?.t;
    const items = facts.items.filter((i) => i.to >= window.from && i.from < window.to);
    const current = at === undefined ? undefined : items.findLast((i) => i.from <= at);
    const tooMany = !!history?.counts;
    const act = actionsOf(shown, { window, items, last: facts.last, tooMany });
    const spanWords = t(`topology:past.span.${span}`);
    const list = listed && (
        <ChangeList
            speaker={{ t, nameOf: facts.nameOf, items: facts.items }}
            items={items}
            current={current}
            t={at}
            open={open}
            chosen={chosen}
            title={t("topology:past.titleIn", { span: spanWords })}
            tooMany={tooMany}
            className={phone ? "h-60 border-t" : "w-90 shrink-0 border-l"}
            onOpen={act.openItem}
            onHost={(c) => act.goTo(c.at, c.host)}
        />
    );
    const last = facts.last;
    const quiet = at === undefined && items.length === 0 && !tooMany && (
        <>
            {t("topology:past.quiet", { span: spanWords })}{" "}
            {last !== undefined && (
                <button type="button" className="rounded-sm text-text-primary underline underline-offset-2 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50" onClick={() => act.goTo(last)}>
                    {t("topology:past.last", { time: `${day(t, last)} ${clock(last).slice(0, 5)}` })}
                </button>
            )}
        </>
    );
    const bar = (
        <TimeBar
            window={window}
            t={at}
            span={span}
            changes={facts.changes}
            counts={history?.counts}
            hosts={facts.links.size}
            playing={player.playing}
            skips={player.skips}
            narrow={phone}
            quiet={quiet}
            onTime={(x) => (x === undefined ? act.toNow() : act.goTo(x))}
            onSpan={act.setSpan}
            onPlay={act.play}
            onStep={act.step}
        >
            <Button variant="outline" size="sm" aria-pressed={listed} className={cn(listed && "bg-surface-hover")} onClick={() => shown.setListed(!listed)}>
                <List />
                {t("topology:past.title")} <span className="text-text-secondary tabular-nums">{tooMany ? "" : items.length}</span>
            </Button>
        </TimeBar>
    );
    return (
        <Frame past={at !== undefined && <PastStrip t={at} onNow={act.toNow} />} onEscape={at === undefined ? undefined : act.toNow} bar={bar} list={list} phone={phone}>
            {at === undefined ? (
                <HostTopology project={project} was={facts.was} />
            ) : (
                <PastPicture facts={facts} t={at} window={window} current={current} chosen={chosen} narrow={phone} slug={project.slug} onChoose={act.choose} />
            )}
        </Frame>
    );
}

interface FrameProps {
    past: ReactNode;
    bar: ReactNode;
    list: ReactNode;
    phone: boolean;
    onEscape?: () => void;
    children: ReactNode;
}

/** On a phone the bar comes first: below the picture it would be out of sight. */
function Frame({ past, bar, list, phone, onEscape, children }: FrameProps) {
    useEscape(!!onEscape, () => onEscape?.());
    return (
        <div className="flex size-full flex-col" data-past={past ? "" : undefined}>
            {past}
            {phone && bar}
            <div className="flex min-h-0 flex-1">
                <div className="relative min-w-0 flex-1 overflow-hidden">{children}</div>
                {!phone && list}
            </div>
            {!phone && bar}
            {phone && list}
        </div>
    );
}

function PastStrip({ t: at, onNow }: { t: number; onNow: () => void }) {
    const t = useT();
    return (
        <div className="flex items-center gap-3 border-b border-border-strong bg-surface-hover px-3 py-1.5 text-sm">
            <History aria-hidden className="size-4 shrink-0" />
            <span className="flex min-w-0 flex-wrap items-baseline gap-x-3">
                <span role="status" className="font-medium">{t("topology:past.viewing")}</span>
                <span className="tabular-nums">
                    {day(t, at)} {clock(at)}
                </span>
                <span className="text-text-secondary max-md:hidden">{fromNow(new Date(at))}</span>
            </span>
            <Button size="sm" className="ml-auto h-7 shrink-0" onClick={onNow}>
                {t("topology:past.toNow")}
            </Button>
        </div>
    );
}
