// Thirty days of a made-up web server, a minute at a time and the same at
// every run. All figures follow from what the host does in that minute: the
// requests of a shop, short bursts, a small job every hour, a backup at night,
// and memory that leaks until a service restarts.

const HOUR = 60; // everything here is in minutes
const DAY = 24 * HOUR;
const LENGTH = 30 * DAY;
const GAP = [9 * HOUR + 7, 10 * HOUR + 43] as const; // the agent was off
/** When the kernel ended a process, counted back: first a leaking container, before it a big export. */
export const KILLED = { container: 40, database: 7 * HOUR };
const EXPORT = 24; // it runs this long until then

// What each hour of the day has of the requests, the last hour being 07.
const REQUESTS = [15, 10, 7, 6, 8, 14, 31, 52, 71, 86, 92, 81, 74, 83, 91, 84, 77, 82, 94, 100, 85, 60, 39, 23].map((r) => r / 100);

interface Value { avg: number; max: number }
interface Minute {
    cpu: Value; memory: Value; swap: Value; load: Value; receive: Value; transmit: Value;
    cpu_pressure: Value; memory_pressure: Value; io_pressure: Value;
}

function random(seed: number) {
    return () => {
        seed = (seed + 0x6d2b79f5) | 0;
        let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 2 ** 32;
    };
}

function simulate(): Minute[] {
    const next = random(20260303);
    const noise = () => next() + next() + next() - 1.5; // about normal, up to 1.5
    const percent = (n: number) => Math.min(100, Math.max(0, n));
    // How far the highest seconds of a minute are above its average.
    const value = (avg: number, spread: number, limit = Infinity): Value => ({ avg, max: Math.min(limit, avg * (1 + spread * next() ** 2)) });
    let slow = 0, fast = 0, caches = 0, burst = 0, load = 0.5, leak = 4, swap = 2, day = 1, backup = 0, held = 0;
    return Array.from({ length: LENGTH }, (_, i) => {
        const ago = LENGTH - i, clock = (i + 8 * HOUR) % DAY, minute = clock % HOUR, hour = Math.floor(clock / HOUR);
        if (clock === 0) day = 0.85 + 0.3 * next();
        slow = 0.985 * slow + 0.05 * noise();
        fast = 0.55 * fast + 0.16 * noise();
        burst = next() < 0.011 ? 0.25 + 0.6 * next() : burst * 0.72;
        const usual = REQUESTS[hour]! + (REQUESTS[(hour + 1) % 24]! - REQUESTS[hour]!) * (minute / HOUR);
        const requests = usual * day * Math.exp(slow + fast) + burst * (0.25 + usual);

        if (clock === 2 * HOUR + 11) backup = 34 + Math.floor(9 * next());
        const copying = backup > 0 ? 0.75 + 0.35 * next() : 0;
        backup--;
        const hourly = minute === 17 || minute === 18 ? 1 : 0;
        const exporting = ago > KILLED.database && ago <= KILLED.database + EXPORT ? (KILLED.database + EXPORT - ago + 1) / EXPORT : 0;
        // Pages written now and then, and what the jobs read.
        const disk = 0.03 + 0.07 * requests * next() + 0.05 * hourly + 0.55 * copying + (exporting && 0.2 + 0.25 * next()) + (next() < 0.02 ? 0.2 * next() : 0);

        const cpu = percent(2.5 + 41 * requests + 4 * hourly + 9 * copying + (exporting && 13) + 1.5 * next());
        load += (0.082 * cpu + 3.2 * disk + 0.25 * noise() - load) * 0.6;
        load = Math.max(0.05, load);

        // A new release now and then, and what the kernel ended.
        const today = ago < KILLED.database;
        if (ago === KILLED.container || ago === KILLED.database || (!today && next() < 0.00018)) leak = ago === KILLED.container ? 4 : ago === KILLED.database ? 7 : 1;
        leak = Math.min(24, leak + (today && ago > KILLED.container ? 0.062 : 0.004) * (0.25 + 1.4 * next() * (0.4 + 2 * requests)));
        caches = 0.97 * caches + 0.22 * noise();
        held = 0.9 * held + 0.1 * requests; // connections stay a while
        const memory = percent(49 + leak + 9 * held + caches + 23 * exporting ** 1.3 + 0.5 * noise());
        swap += memory > 88 ? 0.55 * next() : (2.2 - swap) * 0.0012 + (next() < 0.01 ? 0.12 * noise() : 0);

        const wait = Math.max(0, cpu - 38) / 62;
        return {
            cpu: value(cpu, 0.55, 100),
            memory: value(memory, 0.012, 100),
            swap: value(swap, 0),
            load: value(load, 0.25),
            receive: value(6e4 + 9e5 * requests + 2e5 * hourly, 0.9),
            transmit: value(9e4 + 5.2e6 * requests + 7e6 * copying, 0.7),
            cpu_pressure: value(0.4 + 0.03 * cpu + 34 * wait ** 1.5, 1.3, 100),
            memory_pressure: value(Math.max(0, memory - 85) * 2.6, 0.6, 100),
            io_pressure: value(Math.max(0, 34 * disk - 0.9), 1.1, 100),
        };
    });
}

let minutes: Minute[] | undefined;

/** usageBetween has a point for each `step` seconds, as the server joins them: the average, and the highest. */
export function usageBetween(since: number, until: number, step: number) {
    minutes ??= simulate();
    const points = [];
    for (let at = Math.ceil(since / step) * step; at < until; at += step) {
        const ago = Math.floor((until - at) / 60);
        const from = Math.max(0, LENGTH - ago);
        const joined = minutes.slice(from, from + step / 60).filter((_, i) => ago - i < GAP[0] || ago - i > GAP[1]);
        if (joined.length === 0) continue;
        const names = Object.keys(joined[0]!) as (keyof Minute)[];
        const values = Object.fromEntries(
            names.map((n) => [n, { avg: joined.reduce((sum, m) => sum + m[n].avg, 0) / joined.length, max: Math.max(...joined.map((m) => m[n].max)) }]),
        ) as unknown as Minute;
        points.push({ at, ago, ...values });
    }
    return points;
}
