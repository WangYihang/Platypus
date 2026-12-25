import type * as api from "@/lib/api/schema.gen";

import { clock } from "../world/clock";
import { DAY, now } from "../world/time";

/** When something that runs by itself is due, from a time on. */
export function* dueFrom(time: number, { every, at, time_zone: zone = "UTC", weekday }: api.Schedule): Generator<number> {
    for (let ago = Math.floor((now() - time) / DAY) + 1; ; ago--) {
        const due = clock(ago, `${at}:00`, zone);
        const isDay = () => new Date(clock(ago, "12:00:00", zone) * 1000).toLocaleString("en-US", { weekday: "long", timeZone: zone }).toLowerCase() === weekday;
        if (due > time && (every === "day" || isDay())) yield due;
    }
}

export const nextRun = (schedule: api.Schedule): number => dueFrom(now(), schedule).next().value as number;
