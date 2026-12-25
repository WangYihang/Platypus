import dayjs from "dayjs";

import Mono from "@/components/Mono";
import { locale } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { DiskForecast } from "@/lib/api";

/** When a disk will be full. The date is the same for all readers, as in the
 *  alert, and the days are counted by the calendar of the reader, so that the
 *  two agree in every time zone. */
export default function DiskForecastLine({ of }: { of: DiskForecast }) {
    const day = dayjs(of.full_on);
    const count = day.diff(dayjs().startOf("day"), "day");
    return (
        <p className="text-sm text-text-secondary" data-testid="disk-forecast">
            <Trans
                k={count > 0 ? "host:forecast.inDays" : "host:forecast.now"}
                values={{ mount: of.mountpoint, count, date: day.toDate().toLocaleDateString(locale(), { month: "long", day: "numeric" }) }}
                parts={{ mono: <Mono />, soon: <span className="text-warning" />, date: <span className="whitespace-nowrap" /> }}
            />
        </p>
    );
}
