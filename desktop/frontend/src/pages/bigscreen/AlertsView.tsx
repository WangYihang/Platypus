import { TriangleAlert } from "lucide-react";

import { placeName } from "@/components/hostmap/placeName";
import { type T, translated, useT } from "@/i18n";
import { markColor } from "@/layout/theme";
import type { Display } from "@/lib/api";
import { severityLabel, severityTone } from "@/lib/severity";
import { fromNow } from "@/lib/time";

type Alerts = Display["alerts"];

/** What an alert is about: its kind, or how much of something is used. The
 *  server does not send its title, which can have a path or an address. */
const about = (t: T, { what, percent, kind }: Alerts["worst"][number]) =>
    what ? t(`bigScreen:used.${what}`, { percent: percent ?? 0 }) : translated("alerts:kind", kind, kind);

/** How long ago it was at now, the time of the server: the clock of this machine
 *  can be wrong. */
const ago = (at: number, now: Date) => fromNow(new Date(at - now.getTime() + Date.now()));

/** The worst alerts, each with its host, or else with its place. */
export default function AlertsView({ alerts: { open, worst }, places, now }: { alerts: Alerts; places: Display["places"]; now: Date }) {
    const t = useT();
    const where = (a: Alerts["worst"][number]) => {
        const place = places.find((p) => p.id === a.place);
        return a.host || (place && placeName(place));
    };
    return (
        <div className="flex h-full flex-col px-8 pt-3">
            <ul>
                {worst.map((a, i) => (
                    <li key={`${a.opened_at_ms} ${i}`} className="flex h-14 items-center gap-6 border-b border-border text-lg">
                        <span className="flex w-20 shrink-0 items-center gap-2.5 text-base font-medium">
                            <TriangleAlert aria-hidden className="size-5" style={{ color: markColor(severityTone(a.severity)) }} />
                            {severityLabel(a.severity)}
                        </span>
                        <span className="min-w-0 flex-1 truncate font-semibold">{about(t, a)}</span>
                        <span className="w-56 shrink-0 truncate">{where(a)}</span>
                        <span className="w-32 shrink-0 text-right text-base text-text-secondary tabular-nums">{ago(a.opened_at_ms, now)}</span>
                    </li>
                ))}
            </ul>
            {open > worst.length && <p className="pt-3 text-base text-text-secondary">{t("bigScreen:more", { count: open - worst.length })}</p>}
        </div>
    );
}
