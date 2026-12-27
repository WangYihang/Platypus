import "@xyflow/react/dist/base.css";
import "./graph.css";

import { type FocusEvent, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { type EdgeTypes, type NodeTypes, ReactFlow, type ReactFlowInstance, type Viewport } from "@xyflow/react";

import ZoomButtons from "@/components/ZoomButtons";
import { type T, useT } from "@/i18n";
import type { TopologyLink } from "@/lib/api";
import { written } from "@/lib/nouns";
import { usesMuch } from "@/lib/usage";
import { useMediaQuery } from "@/lib/useMediaQuery";

import { type Arranged, LOW, scaleOf, type Size } from "./arrange";
import { type Broken, brokenOf, waitsForMore } from "./broken";
import { useGlide } from "./glide";
import { LIT_MS, type News } from "./follow";
import { HostCard, type HostNode, LeftCard, type LeftNode, MoreCard, type MoreNode, ServerCard, type ServerNode } from "./HostCard";
import { type HostTree, SERVER } from "./hostTree";
import { labelText } from "./label";
import { isQuick } from "./latency";
import Legend from "./Legend";
import { type HostEdge, HostLine, LineWords, type SharedEdge, SharedLine, type WordsEdge } from "./lines";
import { MORE, type Picture } from "./picture";
import type { Places } from "./places";
import { type Hop, hopText } from "./hops";
import { busyOf, isSlow, rttText, type Traffic, trafficOver, trafficText } from "./quality";
import { scrollPast } from "./scrollPast";
import { GLIDE_MS, parentsOf } from "./stage";
import { useHigh } from "./useHigh";
import { useTroubled } from "./useTroubled";
import { usePointed } from "./usePointed";
import { usePicture } from "./usePicture";

type GraphNode = HostNode | LeftNode | ServerNode | MoreNode;
type GraphEdge = HostEdge | SharedEdge | WordsEdge;

const NODES = { host: HostCard, left: LeftCard, server: ServerCard, more: MoreCard } as NodeTypes;
const EDGES = { host: HostLine, shared: SharedLine, words: LineWords } as EdgeTypes;
/** The library wants two nodes for a line, but ours know their way. */
const ANY_ENDS = { source: "server", target: "server" };

/** Left free around the picture. The name of the library is below it. */
const MARGIN = 20;
/** So that the cards are not below the zoom buttons. */
const BUTTONS = 56;
const MIN_ZOOM = 0.2;
const MAX_ZOOM = 2;
/** So many hosts have the time at each line. */
const FEW = 12;
/** From this width on there is room for the legend beside the server. */
const ROOMY = 1000;

interface Props {
    /** What the picture shows, for who cannot see it. */
    label: string;
    tree: HostTree;
    places: Places;
    /** By host, what has just happened. */
    news: ReadonlyMap<string, News>;
    /** The hosts whose last connection failed, as far as that is known; the
     *  others left theirs for a better one. */
    failed?: ReadonlySet<string>;
    /** By host, how long the line to it takes, in ns. */
    hops?: ReadonlyMap<string, Hop>;
    /** By host, how slow the way was that it left for a better one, in ns. */
    left?: ReadonlyMap<string, number>;
    /** The host whose details are open. */
    chosen?: string;
    /** By host, of those whose connection is not quiet. */
    traffic: Traffics;
    /** Whether the server knows what goes over the lines. */
    trafficKnown?: boolean;
    /** The project's slug. */
    slug: string;
    /** It is what it was: places are those of a whole span of time. */
    past?: boolean;
    /** A host and those between it and the server: the others are dim. */
    way?: ReadonlySet<string>;
    onOpenHost: (id: string) => void;
    onOpenLink: (link: TopologyLink) => void;
    /** It is a small part of a page that scrolls: see scrollPast. The cards
     *  then do not say what the hosts use; it could not be read. */
    pageScrolls: boolean;
}

/**
 * HostGraph is the server and the hosts as cards, with lines for how each is
 * connected. The same hosts are always at the same places, as far as possible.
 * When one takes another way, one first sees which connection failed, and then
 * how the host goes: see stage. See picture for what happens when there are many.
 */
export default function HostGraph(props: Props) {
    const box = useRef<HTMLDivElement>(null);
    const [size, setSize] = useState<Size>();
    useLayoutEffect(() => {
        const measure = () => {
            const { clientWidth: width, clientHeight: height } = box.current!;
            if (width > 0 && height > 0) setSize((s) => (s?.width === width && s.height === height ? s : { width, height }));
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(box.current!);
        return () => observer.disconnect();
    }, []);
    return (
        <div ref={box} className="size-full" {...(props.pageScrolls && scrollPast)}>
            {size && <Graph {...props} size={size} />}
        </div>
    );
}

function Graph({ label, tree, places, news, failed = NOBODY, hops = NONE, left = NONE, chosen, traffic, trafficKnown = false, slug, onOpenHost, onOpenLink, pageScrolls, past = false, way: wayTold, size }: Props & { size: Size }) {
    const t = useT();
    const still = useMediaQuery("(prefers-reduced-motion: reduce)");
    const flow = useRef<ReactFlowInstance<GraphNode, GraphEdge>>(null);
    // The user has moved or zoomed it: it then stays where it is.
    const moved = useRef(false);
    const wentIn = useRef<Size>(undefined);

    const high = useHigh(tree);
    const room = useMemo(() => roomIn(size), [size]);
    const first = useTroubled({ tree, places, news, hops });
    const shown = usePicture({ tree, places, room, usage: !pageScrolls, high, first, past });
    const parents = useMemo(() => parentsOf(tree), [tree]);
    const { at, view, going, held } = useGlide(shown.arranged, parents, { still, plain: past, wait: (held) => waitsForMore({ tree, news, failed, held }, (id) => isSlow(left.get(id))) });
    const broken = useMemo(() => brokenOf({ tree, news, failed, held }), [tree, news, failed, held]);
    // At its old place a host has the latency of the old way, if that is known: it is why it goes.
    const seen = useMemo(() => ({ ...tree, hosts: tree.hosts.map((h) => (held.has(h.id) && h.link ? { ...h, link: { ...h.link, rtt_ns: left.get(h.id) } } : h)) }), [tree, held, left]);
    const [pointed, point] = usePointed();
    // While hosts are on their way, all is to be seen.
    const way = useMemo(() => wayTold ?? (pointed && going.size === 0 ? wayTo(tree, pointed) : undefined), [wayTold, pointed, going, tree]);
    const told = useMemo(() => way ?? (chosen ? wayTo(tree, chosen) : undefined), [way, tree, chosen]);
    const timed = useMemo(() => timesOf(seen, { hops, news, held, way: told }), [seen, hops, news, held, told]);
    const over = useMemo(() => trafficOver(tree, traffic), [tree, traffic]);
    const cards = useMemo(() => cardsOf(shown, seen, { news, going, traffic: over, slug, way, onOpenHost }), [shown, seen, news, going, over, slug, way, onOpenHost]);
    const nodes = useMemo(() => nodesAt(at, cards, going), [at, cards, going]);
    const edges = useMemo(() => edgesOf(t, { ...shown, arranged: at }, seen, { traffic: over, broken, way, timed, held }), [t, shown, at, seen, over, broken, way, timed, held]);
    const all = useMemo(() => middle(view, size), [view, size]);
    // Where it is, or where it is on the way to: what is asked for next starts
    // from there, not from a place on the way.
    const asked = useRef(all);
    const go = useCallback((to: Viewport, duration = 0) => {
        asked.current = to;
        void flow.current?.setViewport(to, { duration });
    }, []);
    useEffect(() => {
        // In another room it is there at once.
        if (!moved.current) go(all, still || wentIn.current !== room ? 0 : GLIDE_MS);
        wentIn.current = room;
    }, [all, room, still, go]);
    const onMove = (e: unknown, at: Viewport) => {
        if (!e) return;
        moved.current = true;
        asked.current = at;
    };

    const duration = still ? 0 : 200;
    // The keyboard may go to a card that is out of sight.
    const show = ({ target }: FocusEvent) => {
        const card = target.closest<HTMLElement>(".react-flow__node");
        const at = card && shown.arranged.cards.find((c) => c.id === card.dataset.id);
        if (!at) return;
        const { x, y, zoom } = asked.current;
        const { width, height } = shown.arranged.card;
        const [left, top] = [at.x * zoom + x, at.y * zoom + y];
        if (left >= 0 && top >= 0 && left + width * zoom <= size.width && top + height * zoom <= size.height) return;
        moved.current = true;
        go({ zoom, x: size.width / 2 - (at.x + width / 2) * zoom, y: size.height / 2 - (at.y + height / 2) * zoom }, duration);
    };

    return (
        <>
            <ReactFlow
                // The library makes it an application, in which a screen
                // reader does not read the cards.
                ref={(e: HTMLDivElement | null) => e?.setAttribute("role", "group")}
                aria-label={label}
                className={pageScrolls ? "page-scrolls" : undefined}
                nodes={nodes}
                edges={edges}
                nodeTypes={NODES}
                edgeTypes={EDGES}
                defaultViewport={all}
                onInit={(instance) => {
                    flow.current = instance;
                }}
                onMoveStart={onMove}
                onMove={onMove}
                onEdgeClick={(_, edge) => {
                    const link = tree.hosts.find((h) => h.id === edge.id)?.link;
                    if (link) onOpenLink(link);
                }}
                onNodeMouseEnter={(_, node) => parents.has(node.id) && point(node.id)}
                onNodeMouseLeave={() => point()}
                onEdgeMouseEnter={(_, edge) => parents.has(edge.id) && point(edge.id)}
                onEdgeMouseLeave={() => point()}
                onFocus={show}
                minZoom={MIN_ZOOM}
                maxZoom={MAX_ZOOM}
                nodesDraggable={false}
                nodesConnectable={false}
                nodesFocusable={false}
                edgesFocusable={false}
                elementsSelectable={false}
                zoomOnDoubleClick={false}
                deleteKeyCode={null}
                selectionKeyCode={null}
            />
            <Legend roomy={size.width >= ROOMY} traffic={trafficKnown} />
            <ZoomButtons
                all={t("topology:graph.showAll")}
                onZoom={(factor) => {
                    moved.current = true;
                    go(zoomed(asked.current, factor, size), duration);
                }}
                onAll={() => {
                    moved.current = false;
                    go(all, duration);
                }}
            />
        </>
    );
}

const marginsIn = ({ width }: Size) => (width < 640 ? MARGIN : BUTTONS);
const NONE: ReadonlyMap<string, never> = new Map<string, never>();
const NOBODY: ReadonlySet<string> = new Set();
const roomIn = (size: Size): Size => ({ width: size.width - 2 * marginsIn(size), height: size.height - 2 * MARGIN });

/** The same middle, larger or smaller. */
function zoomed({ x, y, zoom }: Viewport, factor: number, { width, height }: Size): Viewport {
    const to = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, zoom * factor));
    const by = to / zoom;
    return { zoom: to, x: width / 2 - (width / 2 - x) * by, y: height / 2 - (height / 2 - y) * by };
}

/** Where all of the picture is in sight, in the middle. */
function middle(picture: Size, size: Size): Viewport {
    const zoom = scaleOf(picture, roomIn(size));
    return { zoom, x: (size.width - picture.width * zoom) / 2, y: (size.height - picture.height * zoom) / 2 };
}

type CardData = { height?: number } & (Pick<HostNode, "type" | "data"> | Pick<ServerNode, "type" | "data"> | Pick<MoreNode, "type" | "data">);

/** What is on the cards, by id. It does not change while they glide. */
function cardsOf({ rest }: Picture, { hosts }: HostTree, { news, going, traffic, slug, way, onOpenHost }: Pick<Props, "news" | "traffic" | "slug" | "way" | "onOpenHost"> & { going: ReadonlySet<string> }): Map<string, CardData> {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const count = (of: typeof hosts) => ({ hosts: of.length, online: of.filter((h) => h.state === "online").length });
    const now = Date.now();
    return new Map<string, CardData>([
        ...hosts.map((host): [string, CardData] => {
            const lit = news.get(host.id);
            const data = {
                host,
                through: byId.get(host.parent)?.name,
                // Lit until it is there, and then a moment longer.
                news: lit && (lit.stays || now - lit.at < LIT_MS) ? { ...lit, stays: lit.stays || going.has(host.id) } : undefined,
                faint: way && !way.has(host.id),
                traffic: traffic.get(host.id),
                slug,
                onOpen: onOpenHost,
            };
            return [host.id, { type: "host", data }];
        }),
        [SERVER, { type: "server", height: LOW, data: { ...count(hosts), waiting: hosts.filter((h) => h.state === "waiting").length } }],
        [MORE, { type: "more", data: { ...count(rest), high: rest.filter((h) => usesMuch(h.machine.usage)).length, slug } }],
    ]);
}

function nodesAt({ cards, left, card }: Arranged, on: ReadonlyMap<string, CardData>, going: ReadonlySet<string>): GraphNode[] {
    const place = ({ x, y }: { x: number; y: number }) => ({
        position: { x, y },
        ...card,
        // Else the library measures a node again whenever it is a new object,
        // and draws no line until then.
        measured: card,
        // Elements that cannot be selected get no clicks without this.
        style: { pointerEvents: "all" as const },
    });
    return [
        ...left.flatMap((l): GraphNode[] => {
            const host = on.get(l.id);
            return host?.type === "host" ? [{ ...place(l), id: `left ${l.id}`, type: "left", data: { name: host.data.host.name, faint: host.data.faint } }] : [];
        }),
        // Who goes is above the others.
        ...cards.map((c) => ({ ...place(c), id: c.id || "server", zIndex: going.has(c.id) ? 1 : 0, ...on.get(c.id)! }) as GraphNode),
    ];
}

type Traffics = ReadonlyMap<string, Traffic>;

/** A host and those between it and the server. */
function wayTo({ hosts }: HostTree, host: string): Set<string> {
    const parents = new Map(hosts.map((h) => [h.id, h.parent]));
    const way = new Set<string>();
    for (let at: string | undefined = host; at && !way.has(at); at = parents.get(at)) way.add(at);
    return way;
}

/** The time of a line, and whether it is written there. */
interface Timed {
    ns: number;
    text?: string;
}

/** On a small picture all lines have their time; else those that are not quick, that
 *  have just changed, or that are on the way to the host looked at. */
function timesOf({ hosts }: HostTree, { hops, news, held, way }: Pick<Props, "news" | "way"> & { hops: ReadonlyMap<string, Hop>; held: ReadonlyMap<string, string> }): Map<string, Timed> {
    return new Map(hosts.flatMap(({ id, link }): [string, Timed][] => {
        const from = held.get(id);
        // Of the line it is leaving, only the whole way was measured.
        const ns = from === undefined ? hops.get(id)?.ns : from === SERVER ? link?.rtt_ns : undefined;
        if (!ns) return [];
        const isDifference = (from ?? hops.get(id)!.parent) !== SERVER;
        const isTold = hosts.length <= FEW || !isQuick(ns) || news.has(id) || !!way?.has(id);
        return [[id, { ns, text: isTold ? hopText(ns, isDifference) : undefined }]];
    }));
}

/** The lines to the hosts, over what they share. */
function edgesOf(t: T, { arranged, rest }: Picture, { hosts }: HostTree, { traffic, broken, way: chosen, timed, held }: Pick<Props, "traffic" | "way"> & { broken: ReadonlyMap<string, Broken>; timed: ReadonlyMap<string, Timed>; held: ReadonlyMap<string, string> }): GraphEdge[] {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const nameOf = (id: string) => byId.get(id)?.name ?? t("topology:graph.server");
    const edge = (id: string, from: string, to: string, data: Omit<HostEdge["data"] & object, "title">, more: (string | undefined)[]): HostEdge => {
        const title = [`${nameOf(from)} – ${to}`, ...more].filter(Boolean).join(" · ");
        // Without a label of ours the library reads out the ids of both ends.
        // What is slow is above what is not, and what is broken above all.
        const zIndex = data.faint ? 0 : data.broken ? 500 : 1 + Math.min(400, Math.round((data.ns ?? 0) / 1e6));
        return { id, type: "host", ...ANY_ENDS, zIndex, ariaLabel: title, data: { ...data, title } };
    };
    const ways = arranged.lines.map((l) => l.shared).filter((way) => way.length > 0);
    return [
        ...(ways.length > 0 ? [{ id: "shared", type: "shared" as const, ...ANY_ENDS, ariaLabel: nameOf(SERVER), domAttributes: { "aria-hidden": true }, data: { ways } }] : []),
        ...arranged.lines.flatMap(({ to, own: way, shared }): GraphEdge[] => {
            const host = byId.get(to);
            if (!host) {
                const more = t("topology:graph.more", { count: rest.length, n: written(rest.length) });
                return [edge(to, SERVER, more, { from: SERVER, way, whole: [...shared, ...way], state: "online", busy: "quiet", faint: !!chosen }, [])];
            }
            const { state, link, parent } = host;
            const moved = traffic.get(to);
            const time = timed.get(to);
            // Where only the way from the server is known, a line is quick if all of that is.
            const ns = time?.ns ?? (parent === SERVER || isQuick(link?.rtt_ns) ? link?.rtt_ns : undefined);
            const from = held.get(to) ?? parent;
            const look = { from, way, whole: [...shared, ...way], broken: broken.get(to), state, ns, busy: busyOf(moved), faint: chosen && !chosen.has(to) };
            const line = edge(to, parent, host.name, look, [t(`common:host.${state}`), rttText(link?.rtt_ns), trafficText(moved)]);
            if (state !== "online" || look.broken || !time?.text) return [line];
            const words = { from, way, ns: time.ns, busy: look.busy, text: labelText(time.text, arranged.card), faint: look.faint };
            return [line, { id: `words ${to}`, type: "words", ...ANY_ENDS, zIndex: 1000, ariaLabel: words.text, domAttributes: { "aria-hidden": true }, data: words }];
        }),
    ];
}
