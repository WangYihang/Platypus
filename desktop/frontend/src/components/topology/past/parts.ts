import { byName } from "@/lib/byName";

import type { Point, Size } from "../arrange";
import { SERVER } from "../hostTree";
import { type Links, nextOf, type State } from "./model";
import type { Window } from "./spans";

/** A network of a large one: a box with a square for each host. */
export interface Part extends Point, Size {
    net: string;
    hosts: string[];
    /** The network that most of its hosts went through, or SERVER. */
    up: string;
}
export interface Parts extends Size {
    parts: Part[];
    /** They are below each other as they are connected. If that has no room,
     *  they are in rows, and only the numbers say how. */
    tree: boolean;
}

/** The network of the hosts of which none is known. */
export const NO_NET = "?";

export const TOP: Size = { width: 176, height: 44 };
export const SQUARE = 10;
const WIDTH = 238;
/** Squares side by side. */
const ACROSS = 18;
const GAP = { x: 24, y: 28 };
const BELOW_TOP = 34;
/** Smaller than this the numbers cannot be read. */
const SMALLEST = 0.6;

const heightOf = (hosts: number) => 60 + Math.ceil(hosts / ACROSS) * (SQUARE + 2);

/** Below which network each one is, by most of the links in the window. */
function upOf(nets: readonly string[], links: Links, netOf: (host: string) => string, { from, to }: Window): Map<string, string> {
    const count = new Map(nets.map((n) => [n, new Map<string, number>()]));
    for (const [host, list] of links) {
        for (const l of list) {
            const next = nextOf(l);
            if (next === SERVER || l.from > to || (l.to ?? Infinity) < from) continue;
            const [net, via] = [netOf(host), netOf(next)];
            const of = count.get(net);
            if (of && net !== via) of.set(via, (of.get(via) ?? 0) + 1);
        }
    }
    const up = new Map<string, string>();
    for (const net of nets) {
        const most = [...count.get(net)!].sort((a, b) => b[1] - a[1]).find(([via]) => {
            for (let at: string | undefined = via; at !== undefined; at = up.get(at)) if (at === net) return false;
            return true;
        });
        if (most) up.set(net, most[0]);
    }
    return up;
}

/** Where the boxes are: the same for the whole window, so nothing moves. */
export function partsOf(links: Links, netOf: (host: string) => string, window: Window, room: Size): Parts {
    const hosts = Map.groupBy([...links.keys()], netOf);
    const nets = [...hosts.keys()].sort((a, b) => Number(a === NO_NET) - Number(b === NO_NET) || byName(a, b));
    const up = upOf(nets, links, netOf, window);
    const part = (net: string, at: Point): Part => ({ net, hosts: hosts.get(net)!, up: up.get(net) ?? SERVER, width: WIDTH, height: heightOf(hosts.get(net)!.length), ...at });

    const below = (net: string | undefined) => nets.filter((n) => up.get(n) === net);
    const parts: Part[] = [];
    let columns = 0;
    // The middle of a box is that of those below it.
    const put = (net: string, y: number): number => {
        const next = below(net).map((n) => put(n, y + heightOf(hosts.get(net)!.length) + GAP.y));
        const x = next.length > 0 ? (next[0]! + next.at(-1)!) / 2 : columns++ * (WIDTH + GAP.x);
        parts.push(part(net, { x, y }));
        return x;
    };
    const top = TOP.height + BELOW_TOP;
    for (const net of below(undefined)) put(net, top);
    const width = Math.max(WIDTH, columns * (WIDTH + GAP.x) - GAP.x);
    const height = Math.max(top, ...parts.map((p) => p.y + p.height));
    if (Math.min(room.width / width, room.height / height) >= SMALLEST) return { parts, width, height, tree: true };
    return inRows(nets.map((n) => part(n, { x: 0, y: 0 })), room, top);
}

function inRows(parts: Part[], room: Size, top: number): Parts {
    const across = Math.max(1, Math.floor((room.width + GAP.x) / (WIDTH + GAP.x)));
    let y = top;
    const placed: Part[] = [];
    for (let i = 0; i < parts.length; i += across) {
        const row = parts.slice(i, i + across);
        placed.push(...row.map((p, x) => ({ ...p, x: x * (WIDTH + GAP.x), y })));
        y += Math.max(...row.map((p) => p.height)) + GAP.y / 2;
    }
    return { parts: placed, width: Math.min(across, parts.length) * (WIDTH + GAP.x) - GAP.x, height: y, tree: false };
}

export interface PartState {
    /** How many go through each network, or SERVER. */
    to: [net: string, hosts: number][];
    offline: number;
    /** How many wait for the server. */
    waiting: number;
}

export function stateOfPart({ hosts }: Part, state: State, netOf: (host: string) => string): PartState {
    const to = new Map<string, number>();
    let [offline, waiting] = [0, 0];
    for (const host of hosts) {
        const at = state.get(host);
        if (!at) continue;
        if (at.waiting) waiting++;
        else if (!at.online) offline++;
        else {
            const next = nextOf(at.link);
            const net = next === SERVER ? SERVER : netOf(next);
            to.set(net, (to.get(net) ?? 0) + 1);
        }
    }
    return { to: [...to].sort((a, b) => b[1] - a[1]), offline, waiting };
}
