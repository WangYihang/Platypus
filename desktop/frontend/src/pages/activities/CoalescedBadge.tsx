import { useTranslation } from "react-i18next";

import { ActivityItem } from "../../lib/api";

import { coalescedRange } from "./format";

// "×12, 10:01–10:05" under the time of a row that stands for several
// identical reads (#427). Renders nothing for an ordinary row.
export default function CoalescedBadge({ item }: { item: ActivityItem }) {
    const { t } = useTranslation("activities");
    const r = coalescedRange(item);
    if (!r) return null;
    const vars = { n: r.count.toLocaleString(), from: r.from, to: r.to };
    return (
        <span
            data-testid="activity-coalesced"
            className="text-[11px] text-text-muted whitespace-nowrap"
            title={t("coalesced.title", vars)}
        >
            {t("coalesced.badge", vars)}
        </span>
    );
}

// Extra detail-sheet rows for a coalesced item: how many calls and the
// time range they span. Empty for an ordinary row.
export function useCoalescedDetailRows(
    item: ActivityItem | null,
): Array<{ label: string; value: string }> {
    const { t } = useTranslation("activities");
    const r = item ? coalescedRange(item) : null;
    if (!item || !r) return [];
    return [
        { label: t("coalesced.count"), value: r.count.toLocaleString() },
        {
            label: t("coalesced.range"),
            value: `${new Date(item.first_at ?? item.at).toLocaleString()} – ${new Date(item.last_at ?? item.at).toLocaleString()}`,
        },
    ];
}
