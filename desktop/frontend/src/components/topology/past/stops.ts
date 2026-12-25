import type { Link } from "./model";

/** So long, in ms, a host may take to connect again once a server runs. */
const SOON = 60_000;

/** A server that stops, as for an upgrade, ends the links of all hosts, which
 *  are not offline for that: they wait until it, or another one, takes the
 *  first link again, and a little longer. */
export function waitForServer(links: readonly Link[]) {
    const begun = links.map((l) => l.from).sort((a, b) => a - b);
    for (const link of links) {
        const { to, endedBy } = link;
        if (to !== undefined && endedBy === "server") link.waits = (begun.find((at) => at >= to) ?? to) + SOON;
    }
}
