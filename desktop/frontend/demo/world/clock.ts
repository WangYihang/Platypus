import { DAY, MINUTE, OPENED } from "./time";

const known = new Map<string, number>();
/** How far the clock of a place is ahead of UTC, as it was when it was first asked: that is slow. */
export function ahead(timezone: string): number {
    if (!known.has(timezone)) known.set(timezone, offsetOf(timezone));
    return known.get(timezone)!;
}

function offsetOf(timezone: string): number {
    const there = new Date(Math.floor(Date.now() / 60_000) * 60_000);
    return (Date.parse(`${there.toLocaleString("en-US", { timeZone: timezone })} UTC`) - there.getTime()) / 1000;
}

const seconds = (time: string) => time.split(":").reduce((sum, part) => sum * 60 + Number(part), 0);

/** The time hh:mm:ss, so many days before today, by the clock of the place. */
export function clock(daysBefore: number, time: string, timezone: string): number {
    const offset = ahead(timezone);
    return (Math.floor((OPENED + offset) / DAY) - daysBefore) * DAY + seconds(time) - offset;
}

export interface WorldClock {
    timezone: string;
    at: (daysBefore: number, time: string) => number;
    /** The same on the nth day before today on which an office works. */
    workday: (n: number, time: string) => number;
    isWorkday: (daysBefore: number) => boolean;
}

/** When a host was lost last night, and when it was back. The network of the
 *  last 24 hours has it at any hour, with what came after it: in the small hours,
 *  when that night is not over, it is earlier or the night before. */
export function outageOf({ at }: Pick<WorldClock, "at">): { lost: number; back: number } {
    const nights = [at(0, "03:12:07"), at(0, "01:12:07"), at(1, "03:12:07")];
    const lost = nights.find((t) => t < OPENED - 45 * MINUTE)!;
    return { lost, back: lost + 29 * MINUTE + 19 };
}

/** The clock of the head office. */
export function clockOf(timezone: string, isHoliday: (noon: Date) => boolean = () => false): WorldClock {
    const at = (daysBefore: number, time: string) => clock(daysBefore, time, timezone);
    const isWorkday = (daysBefore: number) => {
        const noon = new Date(at(daysBefore, "12:00:00") * 1000);
        return noon.getUTCDay() % 6 !== 0 && !isHoliday(noon);
    };
    const workday = (n: number, time: string) => {
        let day = 0;
        for (let left = n; left > 0; ) if (isWorkday(++day)) left--;
        return at(day, time);
    };
    return { timezone, at, isWorkday, workday };
}
