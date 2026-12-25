import { useLayoutEffect, useMemo, useRef, useState } from "react";

import { useT } from "@/i18n";
import { counted } from "@/lib/nouns";

import type { Size } from "../arrange";
import type { News } from "../follow";
import HostGraph from "../HostGraph";
import type { Traffic } from "../quality";
import type { Item } from "./items";
import { type State, stateAt, wayOf } from "./model";
import PastHubs from "./PastHubs";
import PastParts from "./PastParts";
import { placesIn, treeAt } from "./plan";
import type { Window } from "./spans";
import type { PastFacts } from "./usePastFacts";
import { clock, day } from "./words";

const NO_TRAFFIC: ReadonlyMap<string, Traffic> = new Map();
/** For how long of the past a change is lit: a part of what the bar shows. */
const LIT_PART = 60;

interface Props {
    facts: PastFacts;
    t: number;
    window: Window;
    /** The last entry of the list up to t. */
    current?: Item;
    chosen?: string;
    narrow: boolean;
    slug: string;
    onChoose: (host: string) => void;
}

/** The network at a time in the past. */
export default function PastPicture({ facts, t: at, window, current, chosen, narrow, slug, onChoose }: Props) {
    const { links, times, changes, large, netOf, nameOf } = facts;
    // The same while nothing changes, so that a film draws only what does.
    const moment = times.findLast((x) => x <= at) ?? window.from;
    const state = useMemo(() => stateAt(links, moment), [links, moment]);
    const recent = (window.to - window.from) / LIT_PART;
    const isLit = !!current && at - current.to < recent;
    const lit = useMemo(() => {
        const kindOf = { new: "back", back: "back", moved: "moved", lost: "lost", stop: undefined } as const;
        // In a large network much goes on at once: not only what the entry has.
        const all = large ? changes.filter((c) => c.at > moment - recent) : current?.changes;
        const now = (isLit && all?.filter((c) => c.at <= moment)) || [];
        return new Map(now.flatMap((c): [string, News][] => {
            const kind = kindOf[c.kind];
            return kind ? [[c.host, { kind, at: c.at, stays: true }]] : [];
        }));
    }, [current, changes, large, isLit, recent, moment]);
    const seen = { state, nameOf, lit, chosen, onChoose };
    if (large) return <Sized>{(room) => <PastParts {...seen} links={links} window={window} room={room} netOf={netOf} />}</Sized>;
    if (narrow) return <PastHubs {...seen} />;
    return <Cards {...{ facts, state, window, lit, chosen, slug, onChoose }} />;
}

interface CardsProps extends Pick<Props, "facts" | "window" | "chosen" | "slug" | "onChoose"> {
    state: State;
    lit: ReadonlyMap<string, News>;
}

/** Up to MANY hosts: as the topology of now, without what only now is known. */
function Cards({ facts: { links, machines }, state, window, lit, chosen, slug, onChoose }: CardsProps) {
    const t = useT();
    const places = useMemo(() => placesIn(links, window), [links, window]);
    const tree = useMemo(() => treeAt(state, machines, (at) => t("topology:past.since", { time: at < window.from ? day(t, at) : clock(at) })), [state, machines, window, t]);
    const way = useMemo(() => (chosen ? wayOf(state, chosen) : undefined), [state, chosen]);
    return (
        <HostGraph
            label={t("topology:graph.label", { hosts: counted(t, "host", tree.hosts.length), links: t("topology:graph.links", { count: tree.hosts.filter((h) => h.link).length }) })}
            tree={tree}
            places={places}
            news={lit}
            traffic={NO_TRAFFIC}
            slug={slug}
            pageScrolls={false}
            past
            way={way}
            onOpenHost={onChoose}
            onOpenLink={(link) => onChoose(link.b)}
        />
    );
}

function Sized({ children }: { children: (room: Size) => React.ReactNode }) {
    const box = useRef<HTMLDivElement>(null);
    const [room, setRoom] = useState<Size>();
    useLayoutEffect(() => {
        const measure = () => setRoom({ width: box.current!.clientWidth, height: box.current!.clientHeight });
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(box.current!);
        return () => observer.disconnect();
    }, []);
    return (
        <div className="size-full p-4">
            <div ref={box} className="size-full">
                {room && room.width > 0 && children(room)}
            </div>
        </div>
    );
}
