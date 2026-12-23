import "@xyflow/react/dist/base.css";
import "./graph.css";

import { type FocusEvent, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { type EdgeTypes, type NodeTypes, ReactFlow, type ReactFlowInstance, type Viewport } from "@xyflow/react";

import ZoomButtons from "@/components/ZoomButtons";
import { type T, useT } from "@/i18n";
import type { TopologyLink } from "@/lib/api";
import { written } from "@/lib/nouns";
import { useMediaQuery } from "@/lib/useMediaQuery";

import { scaleOf, type Size } from "./arrange";
import { HostCard, type HostNode, MoreCard, type MoreNode, ServerCard, type ServerNode } from "./HostCard";
import { type HostTree, SERVER } from "./hostTree";
import { type HostEdge, HostLine, type SharedEdge, SharedLine } from "./lines";
import { MORE, picture, type Picture } from "./picture";
import { busyOf, isSlow, rttText, type Traffic, trafficText } from "./quality";
import { scrollPast } from "./scrollPast";

type GraphNode = HostNode | ServerNode | MoreNode;
type GraphEdge = HostEdge | SharedEdge;

const NODES = { host: HostCard, server: ServerCard, more: MoreCard } as NodeTypes;
const EDGES = { host: HostLine, shared: SharedLine } as EdgeTypes;
/** The library wants two nodes for a line, but ours know their way. */
const ANY_ENDS = { source: "server", target: "server" };

/** Left free around the picture. The name of the library is below it. */
const MARGIN = 20;
/** So that the cards are not below the zoom buttons. */
const BUTTONS = 56;

interface Props {
    /** What the picture shows, for who cannot see it. */
    label: string;
    tree: HostTree;
    /** By host, of those whose connection is not quiet. */
    traffic: Traffics;
    /** The host whose details are open. */
    openHost: string | null;
    /** The project's slug. */
    slug: string;
    onOpenHost: (id: string) => void;
    onOpenLink: (link: TopologyLink) => void;
    /** It is part of a page that scrolls: see scrollPast. */
    pageScrolls: boolean;
}

/**
 * HostGraph is the server and the hosts as cards, with lines for how each is
 * connected. The same hosts are always at the same places. See picture for
 * what happens when there are many.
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

function Graph({ label, tree, traffic, openHost, slug, onOpenHost, onOpenLink, pageScrolls, size }: Props & { size: Size }) {
    const t = useT();
    const still = useMediaQuery("(prefers-reduced-motion: reduce)");
    const flow = useRef<ReactFlowInstance<GraphNode, GraphEdge>>(null);
    // The user has moved or zoomed it: it then stays where it is.
    const moved = useRef(false);

    const shown = useMemo(() => picture(tree, roomIn(size)), [tree, size]);
    const [focused, setFocused] = useState<string | null>(null);
    const nodes = useMemo(() => nodesOf(shown, tree, traffic, slug, onOpenHost), [shown, tree, traffic, slug, onOpenHost]);
    const edges = useMemo(() => edgesOf(t, shown, tree, traffic, [openHost, focused]), [t, shown, tree, traffic, openHost, focused]);
    const all = useMemo(() => middle(shown.arranged, size), [shown, size]);
    useEffect(() => {
        if (!moved.current) void flow.current?.setViewport(all);
    }, [all]);

    const duration = still ? 0 : 200;
    // The keyboard may go to a card that is out of sight.
    const show = ({ target }: FocusEvent) => {
        const card = target.closest<HTMLElement>(".react-flow__node");
        setFocused(card?.dataset.id ?? null);
        const at = card && shown.arranged.cards.find((c) => c.id === card.dataset.id);
        if (!at || !flow.current) return;
        const { x, y, zoom } = flow.current.getViewport();
        const { width, height } = shown.arranged.card;
        const [left, top] = [at.x * zoom + x, at.y * zoom + y];
        if (left >= 0 && top >= 0 && left + width * zoom <= size.width && top + height * zoom <= size.height) return;
        moved.current = true;
        void flow.current.setCenter(at.x + width / 2, at.y + height / 2, { zoom, duration });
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
                onMoveStart={(e) => {
                    if (e) moved.current = true;
                }}
                onEdgeClick={(_, edge) => {
                    const link = linkOf(tree, edge.id);
                    if (link) onOpenLink(link);
                }}
                onFocus={show}
                onBlur={() => setFocused(null)}
                minZoom={0.2}
                maxZoom={2}
                nodesDraggable={false}
                nodesConnectable={false}
                nodesFocusable={false}
                edgesFocusable={false}
                elementsSelectable={false}
                zoomOnDoubleClick={false}
                deleteKeyCode={null}
                selectionKeyCode={null}
            />
            <ZoomButtons
                all={t("topology:graph.showAll")}
                onZoom={(factor) => {
                    moved.current = true;
                    void flow.current?.zoomTo(flow.current.getZoom() * factor, { duration });
                }}
                onAll={() => {
                    moved.current = false;
                    void flow.current?.setViewport(all, { duration });
                }}
            />
        </>
    );
}

const marginsIn = ({ width }: Size) => (width < 640 ? MARGIN : BUTTONS);
const roomIn = (size: Size): Size => ({ width: size.width - 2 * marginsIn(size), height: size.height - 2 * MARGIN });

/** Where all of the picture is in sight, in the middle. */
function middle(picture: Size, size: Size): Viewport {
    const zoom = scaleOf(picture, roomIn(size));
    return { zoom, x: (size.width - picture.width * zoom) / 2, y: (size.height - picture.height * zoom) / 2 };
}

function nodesOf({ arranged, rest }: Picture, { hosts }: HostTree, traffic: Traffics, slug: string, onOpen: (id: string) => void): GraphNode[] {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const count = (of: typeof hosts) => ({ hosts: of.length, online: of.filter((h) => h.state === "online").length });
    return arranged.cards.map(({ id, x, y }): GraphNode => {
        // Elements that cannot be selected get no clicks without this.
        const place = { id: id || "server", position: { x, y }, ...arranged.card, style: { pointerEvents: "all" as const } };
        if (id === SERVER) return { ...place, type: "server", data: count(hosts) };
        if (id === MORE) return { ...place, type: "more", data: { ...count(rest), slug } };
        const host = byId.get(id)!;
        return { ...place, type: "host", data: { host, through: byId.get(host.parent)?.name, traffic: traffic.get(id), slug, onOpen } };
    });
}

type Traffics = ReadonlyMap<string, Traffic>;

/** The lines to the hosts, over what they share, and the other links of the
 *  hosts looked at. */
function edgesOf(t: T, { arranged, rest }: Picture, { hosts, others }: HostTree, traffic: Traffics, lookedAt: (string | null)[]): GraphEdge[] {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const nameOf = (id: string) => byId.get(id)?.name ?? t("topology:graph.server");
    const { width, height } = arranged.card;
    const middles = new Map(arranged.cards.map(({ id, x, y }) => [id, { x: x + width / 2, y: y + height / 2 }]));
    const edge = (id: string, ends: [string, string], data: Omit<HostEdge["data"] & object, "title">, more: (string | undefined)[]): HostEdge => {
        const title = [`${nameOf(ends[0])} – ${ends[1]}`, ...more].filter(Boolean).join(" · ");
        // Without a label of ours the library reads out the ids of both ends.
        return { id, type: "host", ...ANY_ENDS, ariaLabel: title, data: { ...data, title } };
    };
    const ways = arranged.lines.map((l) => l.shared).filter((way) => way.length > 0);
    return [
        ...(ways.length > 0 ? [{ id: "shared", type: "shared" as const, ...ANY_ENDS, ariaLabel: nameOf(SERVER), domAttributes: { "aria-hidden": true }, data: { ways } }] : []),
        ...others.flatMap(({ a, b, link }, i): GraphEdge[] => {
            const [from, to] = [middles.get(a), middles.get(b)];
            if (!from || !to || !(lookedAt.includes(a) || lookedAt.includes(b))) return [];
            const look = { way: [from, to], state: link.up ? ("online" as const) : ("offline" as const), slow: isSlow(link.rtt_ns), busy: "quiet" as const };
            return [edge(`other:${i}`, [a, nameOf(b)], look, [t(link.up ? "topology:link.up" : "topology:link.down"), rttText(link.rtt_ns)])];
        }),
        ...arranged.lines.map(({ to, own: way }): GraphEdge => {
            const host = byId.get(to);
            if (!host) {
                const more = t("topology:graph.more", { count: rest.length, n: written(rest.length) });
                return edge(`to:${to}`, [SERVER, more], { way, state: "online", slow: false, busy: "quiet" }, []);
            }
            const { state, link, parent } = host;
            const moved = traffic.get(to);
            const look = { way, state, slow: isSlow(link?.rtt_ns), busy: busyOf(moved) };
            return edge(`to:${to}`, [parent, host.name], look, [t(`common:host.${state}`), rttText(link?.rtt_ns), trafficText(moved)]);
        }),
    ];
}

function linkOf({ hosts, others }: HostTree, edge: string): TopologyLink | undefined {
    const [kind, ...id] = edge.split(":");
    return kind === "other" ? others[Number(id[0])].link : hosts.find((h) => h.id === id.join(":"))?.link;
}
