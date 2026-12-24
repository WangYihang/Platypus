import { DAY, OPENED } from "./time";

/** How far the clock of a place is ahead of UTC. */
export function ahead(timezone: string): number {
    const there = new Date(Math.floor(Date.now() / 60_000) * 60_000);
    return (Date.parse(`${there.toLocaleString("en-US", { timeZone: timezone })} UTC`) - there.getTime()) / 1000;
}

const seconds = (time: string) => time.split(":").reduce((sum, part) => sum * 60 + Number(part), 0);

/** The time hh:mm:ss, so many days before today, by the clock of the place. */
export function clock(daysBefore: number, time: string, timezone = "Europe/Amsterdam"): number {
    const offset = ahead(timezone);
    return (Math.floor((OPENED + offset) / DAY) - daysBefore) * DAY + seconds(time) - offset;
}

/** The same on the nth day before today on which an office works. */
export function workday(n: number, time: string, timezone?: string): number {
    let day = 0;
    for (let left = n; left > 0; ) {
        day++;
        const weekday = new Date(clock(day, "12:00:00", timezone) * 1000).getUTCDay();
        if (weekday % 6 !== 0) left--;
    }
    return clock(day, time, timezone);
}
