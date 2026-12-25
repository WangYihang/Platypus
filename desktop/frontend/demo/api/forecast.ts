import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { DAY, HOUR, iso, now } from "../world/time";

const DAYS = 17;

/** When the disks of a host are full, by the rule of the server on the curve
 *  that the demo draws (docs/design/disk-forecast.md). */
export function forecasts(h: Host): (api.DiskForecast & { days: number })[] {
    const midnight = Math.floor(now() / DAY) * DAY;
    return h.files.disks.flatMap((disk) => {
        const used = h.files.used(disk);
        const percent = (at: number) => Math.round((h.files.usedAt(disk, at, used) / disk.total) * 1000) / 10;
        const high = (day: number) => Math.max(...Array.from({ length: 24 }, (_, hour) => percent(midnight - (DAYS - day) * DAY + (hour + 1) * HOUR - 60)));
        const highs = Array.from({ length: DAYS }, (_, day) => high(day));
        const grown = highs.slice(7).map((v, i) => v - highs[i]!).sort((a, b) => a - b);
        const [least, most] = [grown[0]!, grown.at(-1)!];
        if (least < 1 || 2 * least < most || percent(now()) >= 100) return [];
        const perDay = (grown[4]! + grown[5]!) / 2 / 7;
        const days = Math.max(0, (100 - highs.at(-1)!) / perDay);
        if (days > 14) return [];
        return [{ mountpoint: outside(disk.mountpoint), full_on: iso(midnight + days * DAY).slice(0, 10), used_percent: percent(now()), growth_per_day: Math.round(perDay * 10) / 10, days }];
    });
}

/** Without what the server does not send. */
export const forecastsOf = (h: Host): api.DiskForecast[] => forecasts(h).map(({ mountpoint, full_on, used_percent, growth_per_day }) => ({ mountpoint, full_on, used_percent, growth_per_day }));
