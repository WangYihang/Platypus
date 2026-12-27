import type { TopologyLink, TopologyMachine, TopologySnapshot } from "@/lib/api";
import { byName } from "@/lib/byName";
import { hostName } from "@/lib/hostName";
import { hostPending } from "@/lib/time";

/** waiting: without a connection as the server had stopped. */
export type HostState = "online" | "offline" | "pending" | "waiting";

/** The id of the server in the tree; no host has it. */
export const SERVER = "";

export interface TreeHost {
    id: string;
    name: string;
    state: HostState;
    machine: TopologyMachine;
    /** The host it is connected through, or SERVER. */
    parent: string;
    /** The link to parent, unless there is none, as for a host offline. */
    link?: TopologyLink;
    /** Since when it is offline, in words, if that is not told from now. */
    since?: string;
}

export interface HostTree {
    /** By name. */
    hosts: TreeHost[];
    /** The links between two hosts, or a host and the server, that the tree
     *  does without. */
    others: { a: string; b: string; link: TopologyLink }[];
    /** When that was, by the clock of the server. */
    at?: number;
}

type Between = HostTree["others"][number];

/** The links with the hosts at their ends in place of the nodes,
 *  without those of a host that is not known. */
function linksBetween(nodes: TopologySnapshot["mesh_nodes"], links: TopologyLink[], known: Map<string, unknown>): Between[] {
    const ends = new Map<string, string>();
    for (const n of nodes) {
        const id = n.kind === "self" ? SERVER : n.host_id;
        if (id !== undefined && known.has(id)) ends.set(n.node_id, id);
    }
    return links.flatMap((link) => {
        const [a, b] = [ends.get(link.a), ends.get(link.b)];
        return a === undefined || b === undefined || a === b ? [] : [{ a, b, link }];
    });
}

/**
 * hostTree is by which way each host is connected to the server: the one
 * over the fewest links that are up, else over any link. A host without a
 * link is directly at the server. The order is by name everywhere, so the
 * same hosts always give the same tree.
 */
export function hostTree({ machines, mesh_nodes, links, generated_at }: Pick<TopologySnapshot, "machines" | "mesh_nodes" | "links"> & Partial<Pick<TopologySnapshot, "generated_at">>): HostTree {
    const known = (machines ?? [])
        .filter((m) => m.approval_status !== "rejected")
        .map((machine) => ({ id: machine.host_id, name: hostName({ ...machine, id: machine.host_id }), machine }))
        .sort((a, b) => byName(a.name, b.name) || (a.id < b.id ? -1 : 1));
    const place = new Map([SERVER, ...known.map((h) => h.id)].map((id, i) => [id, i]));

    const between = linksBetween(mesh_nodes ?? [], links ?? [], place);
    const near = new Map<string, { to: string; link: TopologyLink }[]>([...place.keys()].map((id) => [id, []]));
    for (const { a, b, link } of between) {
        near.get(a)!.push({ to: b, link });
        near.get(b)!.push({ to: a, link });
    }
    for (const list of near.values()) list.sort((x, y) => place.get(x.to)! - place.get(y.to)!);

    const way = new Map<string, { parent: string; link?: TopologyLink }>([[SERVER, { parent: SERVER }]]);
    for (const down of [false, true]) {
        // Nearest first: a map goes on to what is added while it is read.
        for (const id of way.keys()) {
            for (const { to, link } of near.get(id)!) {
                if ((down || link.up) && !way.has(to)) way.set(to, { parent: id, link });
            }
        }
    }
    const used = new Set([...way.values()].map((w) => w.link));
    return {
        hosts: known.map((h) => {
            const by = way.get(h.id) ?? { parent: SERVER };
            // An older server does not say what is online, but sends links of
            // those hosts only.
            const machine = { ...h.machine, online: h.machine.online ?? by.link?.up ?? false };
            return { ...h, ...by, machine, state: hostPending(machine) ? "pending" : machine.online ? "online" : machine.waiting ? "waiting" : "offline" };
        }),
        others: between.filter(({ link }) => !used.has(link)),
        ...(generated_at && { at: Date.parse(generated_at) }),
    };
}

/** All links of a host, first the one it is connected by, with the name of
 *  the other end; none stands for the server. */
export function linksOf({ hosts, others }: HostTree, host: TreeHost): { to?: string; link: TopologyLink }[] {
    const nameOf = (id: string) => hosts.find((h) => h.id === id)?.name;
    return [
        ...(host.link ? [{ to: nameOf(host.parent), link: host.link }] : []),
        ...hosts.flatMap((h) => (h.parent === host.id && h.link ? [{ to: h.name, link: h.link }] : [])),
        ...others.flatMap(({ a, b, link }) => (a === host.id || b === host.id ? [{ to: nameOf(a === host.id ? b : a), link }] : [])),
    ];
}

/** How many hosts are connected through a host, also over others. */
export function countBehind({ hosts }: HostTree, id: string): number {
    const direct = hosts.filter((h) => h.parent === id);
    return direct.reduce((n, h) => n + 1 + countBehind({ hosts, others: [] }, h.id), 0);
}

/** What a link is between, by name. */
export function endsOf({ hosts, others }: HostTree, link: TopologyLink): [string?, string?] {
    const host = hosts.find((h) => h.link === link);
    const other = others.find((o) => o.link === link);
    const [a, b] = host ? [host.parent, host.id] : [other?.a, other?.b];
    return [hosts.find((h) => h.id === a)?.name, hosts.find((h) => h.id === b)?.name];
}
