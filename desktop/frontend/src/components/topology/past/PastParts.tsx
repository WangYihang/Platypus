import { useMemo } from "react";

import { useT } from "@/i18n";
import { cn } from "@/lib/cn";
import { written } from "@/lib/nouns";

import { scaleOf, type Size } from "../arrange";
import { onlineText } from "../HostCard";
import { SERVER } from "../hostTree";
import type { Links } from "./model";
import { NO_NET, type Part, type Parts, partsOf, type PartState, stateOfPart, TOP } from "./parts";
import type { Window } from "./spans";
import { type Seen, ServerLine, Square } from "./squares";

interface Props extends Seen {
    links: Links;
    window: Window;
    room: Size;
    netOf: (host: string) => string;
}

/** The hosts of a large network: a box for each of its networks, a square for
 *  each host. Nothing in it moves; the lines say how many go where. */
export default function PastParts({ links, window, room, netOf, ...seen }: Props) {
    const t = useT();
    const all = useMemo(() => partsOf(links, netOf, window, room), [links, netOf, window, room]);
    const facts = useMemo(() => all.parts.map((part) => ({ part, ...stateOfPart(part, seen.state, netOf) })), [all, seen.state, netOf]);
    const scale = all.tree ? scaleOf(all, room) : 1;
    const nameOf = (net: string) => (net === NO_NET ? t("topology:past.noNet") : net);
    const wayText = (part: Part, [net, n]: PartState["to"][number]) =>
        net === part.net ? t("topology:past.parts.inside", { n: written(n) }) : net === SERVER ? t("topology:past.parts.direct", { n: written(n) }) : t("topology:past.parts.through", { net: nameOf(net), n: written(n) });
    return (
        <div className={cn("relative size-full", !all.tree && "overflow-auto")}>
            <div
                className="absolute top-0 left-0 origin-top-left"
                style={{ width: all.width, height: all.height, transform: `translate(${Math.max(0, (room.width - all.width * scale) / 2)}px,${all.tree ? Math.max(0, (room.height - all.height * scale) / 2) : 0}px) scale(${scale})` }}
            >
                {all.tree && <Lines all={all} facts={facts} />}
                <ServerLine
                    state={seen.state}
                    className="absolute flex-col justify-center rounded-lg border border-border-strong bg-surface px-3"
                    style={{ ...TOP, left: (all.width - TOP.width) / 2 }}
                />
                {facts.map(({ part, to, offline, waiting }) => (
                    <section
                        key={part.net}
                        style={{ width: part.width, height: part.height, left: part.x, top: part.y }}
                        className={cn("absolute flex flex-col gap-1 rounded-lg border border-border bg-surface px-2.5 py-1.5 text-xs text-text-secondary", offline > 0 && "border-danger")}
                    >
                        <h3 className="flex items-baseline justify-between gap-2 text-sm font-medium text-text-primary">
                            <span className="truncate">{nameOf(part.net)}</span>
                            <span className={cn("shrink-0 text-xs font-normal tabular-nums", offline > 0 ? "text-danger" : "text-text-secondary")}>
                                {offline > 0 ? t("topology:past.parts.offline", { offline: written(offline), all: written(part.hosts.length) }) : waiting > 0 ? onlineText(t, 0, waiting, 0) : t("topology:past.parts.online", { online: written(part.hosts.length) })}
                            </span>
                        </h3>
                        <span className="flex flex-wrap content-start gap-0.5">
                            {part.hosts.map((h) => (
                                <Square key={h} host={h} at={seen.state.get(h)} seen={seen} />
                            ))}
                        </span>
                        <span className="mt-auto truncate tabular-nums">{to.map((x) => wayText(part, x)).join(" · ") || t("topology:past.parts.none")}</span>
                    </section>
                ))}
            </div>
        </div>
    );
}

/** Between two rows of boxes, the lines run here. */
const LANE = 15;

function lineOf(part: Part, to: Part | undefined, mid: number): string {
    const [x, y] = [part.x + part.width / 2, part.y];
    if (!to) {
        if (part.up === SERVER) return `M${x},${y}V${TOP.height + LANE}H${mid}V${TOP.height}`;
        const beside = part.x - 12;
        return `M${part.x},${y + LANE}H${beside}V${TOP.height + LANE}H${mid}V${TOP.height}`;
    }
    const down = { x: to.x + to.width / 2, y: to.y + to.height };
    if (down.y < y) return `M${x},${y}V${y - LANE}H${down.x}V${down.y}`;
    // Beside or below it: around both.
    const below = Math.max(part.y + part.height, down.y) + LANE / 2;
    return `M${x + 40},${part.y + part.height}V${below}H${down.x + 40}V${down.y}`;
}

function Lines({ all, facts }: { all: Parts; facts: ({ part: Part } & PartState)[] }) {
    const by = new Map(all.parts.map((p) => [p.net, p]));
    return (
        <svg aria-hidden className="absolute inset-0 overflow-visible" width={all.width} height={all.height}>
            {facts.flatMap(({ part, to }) =>
                to.flatMap(([net, n]) => {
                    if (net === part.net) return [];
                    // Few that are direct although the others are behind a network: a thin line past it.
                    const past = net === SERVER && part.up !== SERVER;
                    return <path key={`${part.net} ${net}`} d={lineOf(part, by.get(net), all.width / 2)} fill="none" strokeWidth={past ? 1.5 : Math.min(8, 1.5 + n / 4)} className={past ? "stroke-border-strong" : "stroke-success"} />;
                }),
            )}
        </svg>
    );
}
