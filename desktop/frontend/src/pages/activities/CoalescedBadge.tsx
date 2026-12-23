import { locale, useT } from "@/i18n";

import { ActivityItem } from "../../lib/api";

import { coalescedRange } from "./format";

// "×12, 10:01–10:05" under the time of a row that stands for several
// identical reads (#427). Renders nothing for an ordinary row.
export default function CoalescedBadge({ item }: { item: ActivityItem }) {
    const t = useT();
    const r = coalescedRange(item);
    if (!r) return null;
    const vars = { n: r.count.toLocaleString(locale()), from: r.from, to: r.to };
    return (
        <span
            data-testid="activity-coalesced"
            className="text-xs text-text-muted whitespace-nowrap"
            title={t("activities:coalesced.title", vars)}
        >
            {t("activities:coalesced.badge", vars)}
        </span>
    );
}

// Extra detail rows for a coalesced item: how many calls and the
// time range they span. Empty for an ordinary row.
export function useCoalescedDetailRows(
    item: ActivityItem,
): Array<{ label: string; value: string }> {
    const t = useT();
    const r = coalescedRange(item);
    if (!r) return [];
    return [
        { label: t("activities:coalesced.count"), value: r.count.toLocaleString(locale()) },
        {
            label: t("activities:coalesced.range"),
            value: `${new Date(item.first_at ?? item.at).toLocaleString(locale())} – ${new Date(item.last_at ?? item.at).toLocaleString(locale())}`,
        },
    ];
}
