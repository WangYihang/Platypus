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
import { type OtherEdge, OtherLine, type TreeEdge, TreeLine } from "./lines";
import { MORE, picture, type Picture } from "./picture";
import { isSlow, rttText } from "./quality";
import { scrollPast } from "./scrollPast";

type GraphNode = HostNode | ServerNode | MoreNode;
type GraphEdge = TreeEdge | OtherEdge;

const NODES = { host: HostCard, server: ServerCard, more: MoreCard } as NodeTypes;
const EDGES = { tree: TreeLine, other: OtherLine } as EdgeTypes;

/** Left free around the picture. The name of the library is below it. */
const MARGIN = 20;
/** So that the cards are not below the zoom buttons. */
const BUTTONS = 56;

interface Props {
    /** What the picture shows, for who cannot see it. */
    label: string;
    tree: HostTree;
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

function Graph({ label, tree, slug, onOpenHost, onOpenLink, pageScrolls, size }: Props & { size: Size }) {
    const t = useT();
    const still = useMediaQuery("(prefers-reduced-motion: reduce)");
    const flow = useRef<ReactFlowInstance<GraphNode, GraphEdge>>(null);
    // The user has moved or zoomed it: it then stays where it is.
    const moved = useRef(false);

    const shown = useMemo(() => picture(tree, roomIn(size)), [tree, size]);
    const nodes = useMemo(() => nodesOf(shown, tree, slug, onOpenHost), [shown, tree, slug, onOpenHost]);
    const edges = useMemo(() => edgesOf(t, shown, tree), [t, shown, tree]);
    const all = useMemo(() => middle(shown.arranged, size), [shown, size]);
    useEffect(() => {
        if (!moved.current) void flow.current?.setViewport(all);
    }, [all]);

    const duration = still ? 0 : 200;
    // The keyboard may go to a card that is out of sight.
    const show = ({ target }: FocusEvent) => {
        const card = target.closest<HTMLElement>(".react-flow__node");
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

function nodesOf({ arranged, rest }: Picture, { hosts }: HostTree, slug: string, onOpen: (id: string) => void): GraphNode[] {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const count = (of: typeof hosts) => ({ hosts: of.length, online: of.filter((h) => h.state === "online").length });
    return arranged.cards.map(({ id, x, y }): GraphNode => {
        // Elements that cannot be selected get no clicks without this.
        const place = { id: id || "server", position: { x, y }, ...arranged.card, style: { pointerEvents: "all" as const } };
        if (id === SERVER) return { ...place, type: "server", data: count(hosts) };
        if (id === MORE) return { ...place, type: "more", data: { ...count(rest), slug } };
        const host = byId.get(id)!;
        return { ...place, type: "host", data: { host, through: byId.get(host.parent)?.name, slug, onOpen } };
    });
}

// Without a label of ours the library reads out the ids of both ends.
function edgesOf(t: T, { arranged, rest }: Picture, { hosts, others }: HostTree): GraphEdge[] {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const nameOf = (id: string) => byId.get(id)?.name ?? t("topology:graph.server");
    const title = (a: string, b: string, state: string, rtt?: number) =>
        [`${nameOf(a)} – ${nameOf(b)}`, state, rttText(rtt)].filter(Boolean).join(" · ");
    const more = `${nameOf(SERVER)} – ${t("topology:graph.more", { count: rest.length, n: written(rest.length) })}`;
    const { width, height } = arranged.card;
    const middles = new Map(arranged.cards.map(({ id, x, y }) => [id, { x: x + width / 2, y: y + height / 2 }]));
    return [
        ...others.flatMap(({ a, b, link }, i): GraphEdge[] => {
            const [from, to] = [middles.get(a), middles.get(b)];
            if (!from || !to) return [];
            const state = link.up ? "online" : "offline";
            const text = title(a, b, t(link.up ? "topology:link.up" : "topology:link.down"), link.rtt_ns);
            return [{ id: `other:${i}`, type: "other", source: a || "server", target: b || "server", ariaLabel: text, data: { from, to, state, slow: isSlow(link.rtt_ns), title: text } }];
        }),
        ...arranged.lines.map((line): GraphEdge => {
            const host = byId.get(line.to);
            const state = host?.state ?? "online";
            const parent = host?.parent ?? SERVER;
            const text = host ? title(parent, line.to, t(`common:host.${state}`), host.link?.rtt_ns) : more;
            return { id: `to:${line.to}`, type: "tree", source: parent || "server", target: line.to, ariaLabel: text, data: { line, state, slow: isSlow(host?.link?.rtt_ns), title: text } };
        }),
    ];
}

function linkOf({ hosts, others }: HostTree, edge: string): TopologyLink | undefined {
    const [kind, ...id] = edge.split(":");
    return kind === "other" ? others[Number(id[0])].link : hosts.find((h) => h.id === id.join(":"))?.link;
}
