// What makes a host busy, and when. Nothing here is a smooth wave: people come by the hour,
// jobs start on the minute, and a weekend is not a working day.

import { ahead } from "./clock";
import { hash } from "./random";
import { DAY, HOUR, MINUTE } from "./time";

/** What each hour of the day has of the visits, from midnight on, about 1 on average. */
const HOURS = {
    shop: [0.38, 0.24, 0.16, 0.11, 0.1, 0.13, 0.23, 0.5, 0.84, 1.15, 1.39, 1.48, 1.31, 1.19, 1.34, 1.47, 1.35, 1.24, 1.32, 1.52, 1.61, 1.37, 0.97, 0.63],
    // Two shifts, each with a break; they change at four.
    workshop: [0.34, 0.2, 0.17, 0.17, 0.18, 0.24, 0.6, 1.35, 1.82, 1.9, 1.86, 1.62, 1.05, 1.66, 1.78, 1.4, 1.1, 1.6, 1.25, 1.52, 1.55, 1.4, 1.2, 0.7],
    office: [0.12, 0.1, 0.1, 0.1, 0.1, 0.14, 0.32, 0.95, 2.05, 2.5, 2.42, 2.2, 1.25, 1.85, 2.35, 2.3, 1.95, 1.3, 0.62, 0.34, 0.25, 0.2, 0.17, 0.14],
};
/** From Sunday on. */
const DAYS = { shop: [1.16, 0.98, 0.94, 0.96, 0.99, 1.02, 1.12], workshop: [0.24, 1.02, 1.05, 1.04, 1.03, 1, 0.9], office: [0.12, 1, 1.05, 1.04, 1, 0.86, 0.16] };

/** By the clock of the hosts. */
export const BACKUP_AT = 2.5 * HOUR;
export const BACKUP_TAKES = 1900;

/** From -0.5 to 0.5: a line through random points, so many seconds apart. */
export function drift(seed: number, at: number, step: number): number {
    const [from, part] = [Math.floor(at / step), (at % step) / step];
    return hash(seed, step, from) * (1 - part) + hash(seed, step, from + 1) * part - 0.5;
}

/** No program is busy all the time: from half to twice as much, about 1 on average. */
export const unrest = (seed: number, at: number) => Math.exp(0.8 * drift(seed, at, 4) + 0.6 * drift(seed, at, 37)) / 1.03;

/** One moment in each stretch of so many seconds: a random one, or always so many seconds after its begin. */
export function* moments(from: number, to: number, every: number, salt: number, after?: number): Generator<[at: number, pick: (n: number) => number]> {
    for (let slot = Math.floor(from / every); slot <= to / every; slot++) {
        const at = Math.floor(slot * every + (after ?? hash(salt, slot) * every));
        if (at > from && at <= to) yield [at, (n) => hash(salt, slot, n)];
    }
}

export interface Rhythm {
    /** How much there is to do, about 1 on average. */
    visits: (at: number) => number;
    /** Jobs that run every hour, from 0 to 1. */
    hourly: (at: number) => number;
}

export function rhythm(seed: number, kind: keyof typeof HOURS, timezone: string): Rhythm {
    const offset = ahead(timezone);
    const noise = (minute: number, step: number) => drift(seed, minute, step);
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

/** More is written on some days than on others, about 1 on average and least at the weekend. */
const share = (day: number) => ([2, 3].includes(day % 7) ? 0.5 : 1.2) * (0.8 + 0.4 * hash(11, day));
const FIRST = 20_000;
const sums = [0];

/** How much data has been added, in days' worth. It never shrinks. */
export function grown(at: number): number {
    const day = Math.floor(at / DAY);
    while (sums.length <= day - FIRST) sums.push(sums.at(-1)! + share(FIRST + sums.length - 1));
    return (sums[day - FIRST] ?? 0) + share(day) * (written(at) - day);
}
