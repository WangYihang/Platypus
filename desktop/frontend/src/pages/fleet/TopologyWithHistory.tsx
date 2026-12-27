import { type ReactNode, useMemo } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { History, List } from "lucide-react";

import InlineError from "@/components/InlineError";
import ChangeList from "@/components/topology/past/ChangeList";
import LatestChange from "@/components/topology/past/LatestChange";
import PastBoundary from "@/components/topology/past/PastBoundary";
import PastPicture from "@/components/topology/past/PastPicture";
import { slowWay } from "@/components/topology/past/slow";
import type { Window } from "@/components/topology/past/spans";
import { failedIn, latestOf, slownessLeft } from "@/components/topology/past/story";
import TimeBar from "@/components/topology/past/TimeBar";
import { actionsOf, useEscape, usePast } from "@/components/topology/past/usePast";
import { type PastFacts, usePastFacts } from "@/components/topology/past/usePastFacts";
import { clock, cutWords, day, whyNow } from "@/components/topology/past/words";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import type { Project, TopologyHistory } from "@/lib/api";
import { cn } from "@/lib/cn";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { useIsPhone, useMediaQuery } from "@/lib/useMediaQuery";
import { useTopology } from "@/pages/hooks/useTopology";
import { useTopologyHistory } from "@/pages/hooks/useTopologyHistory";

import HostTopology from "./HostTopology";

type ProjectRef = Pick<Project, "id" | "slug">;

/** The topology of now, with a bar to look at that of the past, and a list of
 *  what changed. */
export default function TopologyWithHistory({ project }: { project: ProjectRef }) {
    const t = useT();
    const client = useQueryClient();
    const again = (retry: () => void) => {
        client.removeQueries({ queryKey: qk.topologyHistories(project.id) });
        retry();
    };
    return (
        <PastBoundary
            key={project.id}
            instead={(error, retry) => (
                <LiveOnly project={project}>
                    <InlineError error={error} what={t("topology:past.broke")} onRetry={() => again(retry)} />
                </LiveOnly>
            )}
        >
            <LiveAndPast project={project} />
        </PastBoundary>
    );
}

function LiveOnly({ project, was, children }: { project: ProjectRef; was?: PastFacts["was"]; children: ReactNode }) {
    return (
        <div className="flex size-full flex-col">
            <div className="min-h-0 flex-1">
                <HostTopology project={project} was={was} />
            </div>
            <div className="p-3 empty:hidden">{children}</div>
        </div>
    );
}

function LiveAndPast({ project }: { project: ProjectRef }) {
    const still = useMediaQuery("(prefers-reduced-motion: reduce)");
    const shown = usePast(still);

    const { data: snapshot, dataUpdatedAt } = useTopology(project.id);
    const ahead = snapshot?.generated_at ? Date.parse(snapshot.generated_at) - dataUpdatedAt : 0;
    const { data: history, error, refetch } = useTopologyHistory(project.id, shown.span, shown.past?.window, ahead);
    const facts = usePastFacts(snapshot, history);

    if (!history || facts.links.size === 0) {
        return (
            <LiveOnly project={project} was={facts.was}>
                <InlineError error={error} onRetry={refetch} />
            </LiveOnly>
        );
    }
    return <WithHistory project={project} shown={shown} history={history} facts={facts} />;
}

interface WithHistoryProps {
    project: ProjectRef;
    shown: ReturnType<typeof usePast>;
    history: TopologyHistory;
    facts: PastFacts;
}

function WithHistory({ project, shown, history, facts }: WithHistoryProps) {
    const t = useT();
    const phone = useIsPhone();
    const { past, span, listed, open, chosen, player } = shown;
    const live = useMemo((): Window => ({ from: Date.parse(history.from), to: Date.parse(history.to) }), [history]);
    const window = past?.window ?? live;
    const at = past?.t;
    const items = facts.items.filter((i) => i.to >= window.from && i.from < window.to);
    const current = at === undefined ? undefined : items.findLast((i) => i.from <= at);
    const tooMany = !!history.counts;
    const act = actionsOf(shown, { window, items, last: facts.last, tooMany });
    const spanWords = t(`topology:past.span.${span}`);
    const speaker = { t, nameOf: facts.nameOf, items: facts.items, live: at === undefined };
    const failed = useMemo(() => failedIn(facts.links), [facts]);
    const left = useMemo(() => slownessLeft(facts.links), [facts]);
    const latest = useMemo(() => latestOf(facts.causes), [facts]);
    const list = listed && (
        <ChangeList
            speaker={speaker}
            items={items}
            current={current}
            t={at}
            open={open}
            chosen={chosen}
            title={t("topology:past.titleIn", { span: spanWords })}
            cut={cutWords(speaker, facts.cut)}
            tooMany={tooMany}
            className={phone ? "h-60 border-t" : "w-90 shrink-0 border-l"}
            onOpen={act.openItem}
            onHost={(c) => act.goTo(c.at, c.host)}
        />
    );
    const bar = (
        <TimeBar
            window={window}
            t={at}
            span={span}
            changes={facts.changes}
            counts={history.counts}
            hosts={facts.links.size}
            playing={player.playing}
            skips={player.skips}
            narrow={phone}
            onTime={(x) => (x === undefined ? act.toNow() : act.goTo(x))}
            onSpan={act.setSpan}
            onPlay={act.play}
            onStep={act.step}
        >
            <ListButton listed={listed} count={tooMany ? undefined : items.length} onListed={shown.setListed} />
        </TimeBar>
    );
    return (
        <Frame past={at !== undefined && <PastStrip t={at} onNow={act.toNow} />} onEscape={at === undefined ? undefined : act.toNow} bar={bar} list={list} phone={phone}>
            {at === undefined ? (
                <HostTopology
                    project={project}
                    was={facts.was}
                    failed={failed}
                    left={left}
                    whyOf={(host) => whyNow({ ...speaker, items: facts.causes }, facts.links.get(host)?.at(-1), facts.changes)}
                    below={
                        tooMany
                            ? undefined
                            : (tree, hops) => <LatestChange speaker={{ ...speaker, items: facts.causes }} item={latest} slow={slowWay(tree, hops, facts.links)} now={window.to} none={<Quiet span={spanWords} last={facts.last} onLast={act.goTo} />} onOpen={act.openItem} />
                    }
                />
            ) : (
                <PastPicture facts={facts} t={at} window={window} current={current} chosen={chosen} narrow={phone} slug={project.slug} onChoose={act.choose} />
            )}
        </Frame>
    );
}

function ListButton({ listed, count, onListed }: { listed: boolean; count?: number; onListed: (listed: boolean) => void }) {
    const t = useT();
    return (
        <Button variant="outline" size="sm" aria-pressed={listed} className={cn(listed && "bg-surface-hover")} onClick={() => onListed(!listed)}>
            <List />
            {t("topology:past.title")} <span className="text-text-secondary tabular-nums">{count}</span>
        </Button>
    );
}

/** That nothing changed, and when something last did. */
function Quiet({ span, last, onLast }: { span: string; last?: number; onLast: (last: number) => void }) {
    const t = useT();
    return (
        <>
            {t("topology:past.quiet", { span })}{" "}
            {last !== undefined && (
                <Button variant="link" className="h-auto p-0 font-normal text-text-primary underline underline-offset-2" onClick={() => onLast(last)}>
                    {t("topology:past.last", { time: `${day(t, last)} ${clock(last).slice(0, 5)}` })}
                </Button>
            )}
        </>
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
