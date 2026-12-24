// What makes a host busy, and when. Nothing here is a smooth wave: people come by the hour,
// jobs start on the minute, and a weekend is not a working day.

import { hash } from "./random";
import { DAY, HOUR, MINUTE } from "./time";

/** What each hour of the day has of the visits, from midnight on, about 1 on average. */
const HOURS = {
    shop: [0.38, 0.24, 0.16, 0.11, 0.1, 0.13, 0.23, 0.5, 0.84, 1.15, 1.39, 1.48, 1.31, 1.19, 1.34, 1.47, 1.35, 1.24, 1.32, 1.52, 1.61, 1.37, 0.97, 0.63],
    office: [0.12, 0.1, 0.1, 0.1, 0.1, 0.14, 0.32, 0.95, 2.05, 2.5, 2.42, 2.2, 1.25, 1.85, 2.35, 2.3, 1.95, 1.3, 0.62, 0.34, 0.25, 0.2, 0.17, 0.14],
};
/** From Sunday on. */
const DAYS = { shop: [1.16, 0.98, 0.94, 0.96, 0.99, 1.02, 1.12], office: [0.12, 1, 1.05, 1.04, 1, 0.86, 0.16] };
const OFFICE = new Set(["files", "mail", "ci"]);

export const BACKUP_AT = 2.5 * HOUR;
export const BACKUP_TAKES = 1900;

/** How far the clock of a place is ahead of UTC. */
function ahead(timezone: string): number {
    const there = new Date(Math.floor(Date.now() / 60_000) * 60_000);
    return (Date.parse(`${there.toLocaleString("en-US", { timeZone: timezone })} UTC`) - there.getTime()) / 1000;
}

export interface Rhythm {
    /** How much there is to do, about 1 on average. */
    visits: (at: number) => number;
    /** Jobs that run every hour, from 0 to 1. */
    hourly: (at: number) => number;
}

export function rhythm(seed: number, role: string, timezone: string): Rhythm {
    const kind = OFFICE.has(role) ? "office" : "shop";
    const offset = ahead(timezone);
    /** A line through random points, so many minutes apart. */
    const noise = (minute: number, step: number) => {
        const [from, part] = [Math.floor(minute / step), (minute % step) / step];
        return hash(seed, step, from) * (1 - part) + hash(seed, step, from + 1) * part - 0.5;
    };
    /** A crowd for a few minutes, now and then. */
    const burst = (minute: number) => {
        let sum = 0;
        for (let ago = 0; ago < 8; ago++) if (hash(seed, 5, minute - ago) < 0.011) sum += (0.4 + hash(seed, 6, minute - ago)) * 0.7 ** ago;
        return sum;
    };
    return {
        visits(at) {
            const local = at + offset;
            const [hours, minute] = [(local % DAY) / HOUR, Math.floor(at / MINUTE)];
            const [from, to] = [HOURS[kind][Math.floor(hours)]!, HOURS[kind][Math.floor(hours + 1) % 24]!];
            // The first of January 1970 was a Thursday.
            const day = DAYS[kind][(Math.floor(local / DAY) + 4) % 7]!;
            const uneven = Math.exp(0.35 * noise(minute, 190) + 0.5 * noise(minute, 23) + 0.6 * noise(minute, 3) + 0.35 * noise(minute, 1));
            return (from + (to - from) * (hours % 1)) * day * uneven + burst(minute) * (0.3 + from);
        },
        hourly: (at) => (Math.floor(at / MINUTE) % 60 === 17 ? 0.6 + 0.4 * hash(seed, 7, Math.floor(at / HOUR)) : 0),
    };
}

/** How many days' worth of writing there has been: during the day, hardly at night. */
export function written(at: number): number {
    const hours = (at % DAY) / HOUR;
    return Math.floor(at / DAY) + (hours < 7 ? 0.05 * (hours / 7) : hours < 19 ? 0.05 + (0.85 * (hours - 7)) / 12 : 0.9 + (0.1 * (hours - 19)) / 5);
}
