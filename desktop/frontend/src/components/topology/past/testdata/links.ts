// Networks for the tests: an outage of a gateway, and what a run of
// scripts/relaylab with 272 hosts recorded when 264 of them lost their direct
// way to the server within 9 seconds.
import type { PastLink, TopologyHistory, TopologyMachine } from "@/lib/api";

import text from "./lab.txt?raw";

const iso = (ms: number) => new Date(ms).toISOString();
const direct = { way: "direct" as const };
const through = (via: string) => ({ way: "host" as const, via });

export const NIGHT = new Date(2026, 11, 25, 3, 0, 0).getTime();
export const FROM = NIGHT - 3_600_000;
export const TO = NIGHT + 7_200_000;
const second = (s: number) => iso(NIGHT + s * 1000);

export const WEB = Array.from({ length: 14 }, (_, i) => `web-${String(i + 1).padStart(2, "0")}`);
/** gw-01 is lost at 03:10:00. The web hosts find gw-02 after 5 to 9 seconds and
 *  return after gw-01 is back at 03:40:00; pos-01 is only reached through it. */
export function outage(): Pick<TopologyHistory, "links"> {
    const long = iso(FROM - 86_400_000);
    const lost = second(600);
    const links: PastLink[] = [
        { host_id: "gw-01", ...direct, start: long, end: lost, ended_by: "agent", rtt_ms: 12 },
        { host_id: "gw-01", ...direct, start: second(2400), why: "silent", rtt_ms: 12 },
        { host_id: "gw-02", ...direct, start: long, rtt_ms: 38 },
        { host_id: "log-01", ...through("gw-02"), start: long, rtt_ms: 40 },
        { host_id: "pos-01", ...through("gw-01"), start: long, end: lost, ended_by: "agent", rtt_ms: 14 },
        { host_id: "pos-01", ...through("gw-01"), start: second(2403), why: "ended", rtt_ms: 14 },
    ];
    WEB.forEach((host_id, i) => {
        const found = second(605 + (i % 5));
        const home = second(2460 + i * 20);
        links.push(
            { host_id, ...through("gw-01"), start: long, end: lost, ended_by: "agent", rtt_ms: 16 },
            { host_id, ...through("gw-02"), start: found, end: home, ended_by: "agent", why: "silent", rtt_ms: 42 },
            { host_id, ...through("gw-01"), start: home, why: "faster", rtt_ms: 16 },
        );
    });
    return { links };
}

export const machinesOf = ({ links }: Pick<TopologyHistory, "links">) =>
    new Map([...new Set(links.map((l) => l.host_id))].map((id) => [id, { host_id: id, hostname: id, os: "linux", approval_status: "approved", online: true, sessions: [], last_seen_at: "" } as unknown as TopologyMachine]));

/** The run in the lab, from its start on; times in seconds from NIGHT. */
export function lab(): Pick<TopologyHistory, "links" | "networks"> {
    const [head, events] = text.split("events:\n") as [string, string];
    const networks: Record<string, string> = {};
    for (const line of head.split("networks:\n")[1]!.trim().split("\n")) {
        const [nets, names] = line.split(": ") as [string, string];
        for (const name of names.split(" ")) networks[name] = nets.split(" ")[0]!;
    }
    const whys = ["ended", "silent", "faster"] as const;
    const links = Object.keys(networks).map((host_id): PastLink => ({ host_id, ...direct, start: iso(FROM - 1000), rtt_ms: 1 }));
    const last = new Map(links.map((l) => [l.host_id, l]));
    const why = new Map<string, (typeof whys)[number]>();
    for (const line of events.trim().split("\n").slice(1)) {
        const [t, host, event, next, , ms, reason] = line.split(",") as [string, string, string, string, string, string, string];
        const at = second(Number(t));
        if (event === "down") {
            Object.assign(last.get(host)!, { end: at, ended_by: "agent" });
            why.set(host, whys[Number(reason)]!);
            continue;
        }
        const link: PastLink = { host_id: host, ...(next === "server" ? direct : through(next)), start: at, rtt_ms: Number(ms), why: why.get(host) };
        // A better way replaces the old one at once.
        if (link.why === "faster") last.get(host)!.end = at;
        links.push(link);
        last.set(host, link);
    }
    return { links, networks };
}
