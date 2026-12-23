import { useMemo, useState } from "react";

import { font, palette, radius, space } from "../../../layout/theme";
import type { ConfigLeak, Risk } from "../../../lib/api";

import LeakRow from "./LeakRow";
import { compareRisk, RISKS, riskTone } from "./riskTone";
import { findingText } from "@/lib/findingText";
import { severityTone } from "@/lib/severity";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { translated, useT } from "@/i18n";

interface Props {
    leaks: ConfigLeak[];
}

// LeaksList renders the leak rows grouped by category, sorted within
// each group by risk descending. A small filter bar above the list
// lets the operator narrow by risk and free-text search across title
// and location — categories are shown as group headers so a category
// filter would be redundant.
export function LeaksList({ leaks: sent }: Props) {
    const t = useT();
    // The texts follow the language, and t changes with it.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
    const leaks = useMemo(() => sent.map((l) => findingText(l.leak_id, l)), [sent, t]);
    const [riskFilter, setRiskFilter] = useState<Set<Risk>>(new Set());
    const [q, setQ] = useState("");

    const filtered = useMemo(() => {
        const needle = q.trim().toLowerCase();
        return leaks.filter((l) => {
            if (riskFilter.size > 0 && !riskFilter.has(l.risk)) return false;
            if (needle) {
                const hay = (l.title + " " + l.location + " " + l.pattern).toLowerCase();
                if (!hay.includes(needle)) return false;
            }
            return true;
        });
    }, [leaks, riskFilter, q]);

    const grouped = useMemo(() => {
        const map = new Map<string, ConfigLeak[]>();
        for (const l of filtered) {
            const arr = map.get(l.category) ?? [];
            arr.push(l);
            map.set(l.category, arr);
        }
        return Array.from(map.entries())
            .sort((a, b) => a[0].localeCompare(b[0]))
            .map(
                ([cat, items]) =>
                    [
                        cat,
                        items.slice().sort((a, b) => compareRisk(a.risk, b.risk)),
                    ] as const,
            );
    }, [filtered]);

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <FilterBar
                riskFilter={riskFilter}
                onToggleRisk={(r) =>
                    setRiskFilter((prev) => {
                        const next = new Set(prev);
                        if (next.has(r)) next.delete(r);
                        else next.add(r);
                        return next;
                    })
                }
                q={q}
                onQChange={setQ}
                total={leaks.length}
                shown={filtered.length}
            />
            {grouped.length === 0 ? (
                <div
                    style={{
                        padding: space[4],
                        textAlign: "center",
                        fontSize: font.size.sm,
                        color: palette.textMuted,
                        border: `1px dashed ${palette.border}`,
                        borderRadius: radius.md,
                    }}
                >
                    {leaks.length === 0
                        ? t("host:config.noLeaks")
                        : t("host:config.noneMatch")}
                </div>
            ) : (
                grouped.map(([cat, items]) => (
                    <CategoryGroup key={cat} category={cat} items={items} />
                ))
            )}
        </div>
    );
}

function CategoryGroup({
    category,
    items,
}: {
    category: string;
    items: ConfigLeak[];
}) {
    return (
        <div>
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[2],
                    marginBottom: space[1],
                }}
            >
                <span
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        fontWeight: 600,
                        textTransform: "uppercase",
                        letterSpacing: 0.5,
                    }}
                >
                    {translated("security:category", category, category)}
                </span>
                <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    {items.length}
                </span>
            </div>
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                {items.map((l) => (
                    <LeakRow key={l.id} leak={l} />
                ))}
            </div>
        </div>
    );
}

function FilterBar({
    riskFilter,
    onToggleRisk,
    q,
    onQChange,
    total,
    shown,
}: {
    riskFilter: Set<Risk>;
    onToggleRisk: (r: Risk) => void;
    q: string;
    onQChange: (s: string) => void;
    total: number;
    shown: number;
}) {
    const t = useT();
    return (
        <div
            style={{
                display: "flex",
                alignItems: "center",
                gap: space[2],
                flexWrap: "wrap",
            }}
        >
            <div style={{ display: "inline-flex", gap: 4 }}>
                {RISKS.map((r) => {
                    const active = riskFilter.has(r);
                    return (
                        <button
                            key={r}
                            type="button"
                            onClick={() => onToggleRisk(r)}
                            aria-pressed={active}
                            className="inline-flex min-h-6 cursor-pointer items-center"
                        >
                            <Badge tone={active ? severityTone(r) : "neutral"}>{riskTone(r).label}</Badge>
                        </button>
                    );
                })}
            </div>
            <Input
                type="search"
                value={q}
                onChange={(e) => onQChange(e.target.value)}
                placeholder={t("host:config.filter")}
                className="h-8 min-w-50 flex-1"
            />
            <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                {shown === total ? t("host:config.leaks", { count: total }) : `${shown} / ${total}`}
            </span>
        </div>
    );
}

export default LeaksList;
