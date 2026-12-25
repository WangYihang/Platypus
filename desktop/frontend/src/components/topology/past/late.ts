import type { Link } from "./model";

/** By this much, in ms, the server may be late when a host falls silent. */
const LATE = 60_000;

/** The server notices late that a host without power is gone, and that host
 *  cannot say more. But those behind it know when they last heard something
 *  through it, so it was lost then, and with it who has not come back. */
export function correctLate(links: Iterable<Link>) {
    const ended = [...links].filter((l): l is Link & { to: number } => l.to !== undefined);
    const behind = Map.groupBy(ended, (l) => l.via);
    const late = (l: Link) => l.endedBy === "notice";
    const near = (host: string, to: number) => (behind.get(host) ?? []).filter((l) => l.to <= to && to - l.to < LATE);
    const correct = (link: Link & { to: number }, at: number) => {
        const to = Math.max(at, link.from);
        // A host may say that it is behind itself, or two behind each other.
        if (to >= link.to) return;
        // Who is behind it may have been noticed a little later than it was.
        const others = near(link.host, link.to + LATE / 2).filter((l) => late(l) && l.to > at);
        link.to = to;
        for (const other of others) correct(other, at);
    };
    for (const link of ended.filter(late)) {
        const heard = near(link.host, link.to).filter((l) => l.endedBy === "agent").map((l) => l.to);
        if (heard.length > 0) correct(link, Math.max(...heard));
    }
}
