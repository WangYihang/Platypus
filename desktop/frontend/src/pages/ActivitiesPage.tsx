import { useCallback, useMemo, useState } from "react";
import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { Clock, Download, Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import RefreshButton from "../components/RefreshButton";
import Toolbar from "../components/Toolbar";
import { useCurrentProject } from "../layout/ProjectShell";
import { getSessionUser } from "../lib/auth";
import { humanizeError } from "../lib/humanizeError";
import {
    ActivityItem,
    ActivityOutcome,
    ActivitySource,
    exportProjectActivitiesBlob,
    listProjectActivities,
    ListActivitiesOpts,
    ListActivitiesResponse,
} from "../lib/api";
import { qk } from "../lib/queryKeys";
import { useDebouncedValue } from "../lib/useDebouncedValue";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import { QuickFilterPreset, applyQuickFilter } from "./activities/quickFilters";
import {
    CATEGORY_OPTIONS,
    TimeRange,
    rangeToFrom,
    totalLabel,
} from "./activities/format";
import ActivityDetailSheet from "./activities/ActivityDetailSheet";
import ActivityTable from "./activities/ActivityTable";
import MultiSelectPopover from "./activities/MultiSelectPopover";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import { PageBody } from "@/components/PageShell";

// ACTIVITY_SEARCH_DEBOUNCE_MS is how long the search box waits after
// the last keystroke before it queries the server (#427).
export const ACTIVITY_SEARCH_DEBOUNCE_MS = 300;

const isBlank = (s: string) => s === "";

// The server counts matches only on the first page (include_total) and
// stops at a cap; totalCapped marks a lower-bound total.
function firstPageTotal(pages: ListActivitiesResponse[] | undefined): {
    total: number | null;
    totalCapped: boolean;
} {
    const first = pages?.[0];
    return { total: first?.total ?? null, totalCapped: first?.total_capped === true };
}

// /projects/:slug/activities — paginated, filterable, project-scoped view
// of the unified activity log. Clicking a row opens a right-side sheet
// with the full structured meta payload.
export default function ActivitiesPage() {
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const { t } = useTranslation("activities");

    const [range, setRange] = useState<TimeRange>("7d");
    const [categories, setCategories] = useState<string[]>([]);
    // sources stays an array on the wire so a future "human + system" combo
    // doesn't need a new endpoint shape.
    const [sources, setSources] = useState<ActivitySource[]>([]);
    const [actor, setActor] = useState("");
    const [outcome, setOutcome] = useState<ActivityOutcome | "">("");
    const [query, setQuery] = useState("");
    // Typing sends one search once the user pauses; clearing the box
    // shows everything at once.
    const debouncedQuery = useDebouncedValue(
        query.trim(),
        ACTIVITY_SEARCH_DEBOUNCE_MS,
        isBlank,
    );
    const [includeGlobal, setIncludeGlobal] = useState(false);
    const [selected, setSelected] = useState<ActivityItem | null>(null);

    const me = getSessionUser();

    const onQuickFilter = useCallback(
        (preset: QuickFilterPreset) => {
            const patch = applyQuickFilter(preset, {
                username: me?.username ?? "",
            });
            if (patch.actor !== undefined) setActor(patch.actor);
            if (patch.outcome !== undefined) setOutcome(patch.outcome);
            if (patch.query !== undefined) setQuery(patch.query);
            if (patch.range !== undefined) setRange(patch.range);
            if (patch.categories !== undefined) setCategories(patch.categories);
            if (patch.sources !== undefined) setSources(patch.sources);
        },
        [me?.username],
    );

    const fromDate = useMemo(() => rangeToFrom(range), [range]);

    const buildOpts = useCallback(
        (cursor?: string): ListActivitiesOpts => ({
            from: fromDate ?? undefined,
            category: categories.length ? categories : undefined,
            sources: sources.length ? sources : undefined,
            actor: actor.trim() || undefined,
            outcome: outcome || undefined,
            q: debouncedQuery || undefined,
            includeGlobal,
            limit: 50,
            cursor,
            includeTotal: !cursor, // only fetch total on page 1
        }),
        [fromDate, categories, sources, actor, outcome, debouncedQuery, includeGlobal],
    );

    const baseOpts = useMemo(() => buildOpts(), [buildOpts]);
    const activitiesQuery = useInfiniteQuery({
        queryKey: qk.activities(project.id, baseOpts),
        queryFn: ({ pageParam }) =>
            listProjectActivities(
                project.id,
                buildOpts((pageParam as string | null) ?? undefined),
            ),
        initialPageParam: null as string | null,
        getNextPageParam: (last) => last.next_cursor ?? null,
    });

    const items = useMemo<ActivityItem[] | null>(() => {
        if (!activitiesQuery.data) return null;
        return activitiesQuery.data.pages.flatMap((p) => p.items);
    }, [activitiesQuery.data]);
    const { total, totalCapped } = firstPageTotal(activitiesQuery.data?.pages);
    const nextCursor: string | null =
        activitiesQuery.data?.pages.at(-1)?.next_cursor ?? null;
    const loading = activitiesQuery.isFetching && !activitiesQuery.isFetchingNextPage;
    const loadingMore = activitiesQuery.isFetchingNextPage;
    const error = activitiesQuery.error;

    const refresh = useCallback(() => {
        return queryClient.invalidateQueries({
            queryKey: qk.activities(project.id, baseOpts),
        });
    }, [queryClient, project.id, baseOpts]);

    const loadMore = useCallback(() => {
        if (!nextCursor) return;
        activitiesQuery.fetchNextPage().catch((e) => {
            toast.error(`load more: ${humanizeError(e)}`);
        });
    }, [activitiesQuery, nextCursor]);

    const handleExport = useCallback(
        async (format: "jsonl" | "csv") => {
            try {
                const blob = await exportProjectActivitiesBlob(project.id, {
                    ...buildOpts(),
                    format,
                });
                const url = URL.createObjectURL(blob);
                const a = document.createElement("a");
                a.href = url;
                a.download = `activities-${project.slug}.${format}`;
                a.click();
                URL.revokeObjectURL(url);
                toast.success(`Exported activities as ${format.toUpperCase()}`);
            } catch (e) {
                toast.error(`export: ${humanizeError(e)}`);
            }
        },
        [project.id, project.slug, buildOpts],
    );

    const subtitle = useMemo(
        () => totalLabel(t, items, total, totalCapped),
        [t, items, total, totalCapped],
    );

    return (
        <PageBody>
            <div
                data-testid="activities-quick-filters"
                className="flex flex-wrap gap-2"
            >
                <Button
                    size="xs"
                    variant="outline"
                    title="Filter to your actions over the last 24h"
                    disabled={!me?.username}
                    onClick={() => onQuickFilter("my")}
                >
                    My actions
                </Button>
                <Button
                    size="xs"
                    variant="outline"
                    title="Show only events with outcome = error"
                    onClick={() => onQuickFilter("failures")}
                >
                    Failures
                </Button>
                <Button
                    size="xs"
                    variant="outline"
                    title="Narrow the time window to the last 24 hours"
                    onClick={() => onQuickFilter("24h")}
                >
                    Last 24h
                </Button>
                <Button
                    size="xs"
                    title="Reset every filter"
                    variant="ghost"
                    onClick={() => onQuickFilter("clear")}
                >
                    Clear
                </Button>
            </div>
            <Toolbar
                left={
                    // Wraps, so the actor and search boxes keep a usable
                    // width: they are the only way to filter by them.
                    <div className="flex flex-wrap items-center gap-2">
                        <ToggleGroup
                            type="single"
                            value={sources[0] ?? "all"}
                            variant="outline"
                            size="sm"
                            onValueChange={(v) => {
                                if (!v || v === "all") setSources([]);
                                else setSources([v as ActivitySource]);
                            }}
                        >
                            <ToggleGroupItem value="all" title="All sources">
                                All
                            </ToggleGroupItem>
                            <ToggleGroupItem value="human" title="Actions initiated by a user or API token">
                                Users
                            </ToggleGroupItem>
                            <ToggleGroupItem value="agent" title="Agent link lifecycle events">
                                Agents
                            </ToggleGroupItem>
                            <ToggleGroupItem value="system" title="Server-side background events">
                                System
                            </ToggleGroupItem>
                        </ToggleGroup>

                        <ToggleGroup
                            type="single"
                            value={range}
                            variant="outline"
                            size="sm"
                            onValueChange={(v) => {
                                if (v) setRange(v as TimeRange);
                            }}
                        >
                            <ToggleGroupItem value="24h">24h</ToggleGroupItem>
                            <ToggleGroupItem value="7d">7d</ToggleGroupItem>
                            <ToggleGroupItem value="30d">30d</ToggleGroupItem>
                            <ToggleGroupItem value="all">All</ToggleGroupItem>
                        </ToggleGroup>

                        <MultiSelectPopover
                            label="Category"
                            options={CATEGORY_OPTIONS}
                            selected={categories}
                            onChange={setCategories}
                        />

                        <OptionSelect
                            aria-label="Outcome"
                            size="sm"
                            className="min-w-[140px]"
                            value={outcome}
                            onChange={(v) => setOutcome(v as ActivityOutcome | "")}
                            options={[{ value: "", label: "All outcomes" }, "success", "denied", "error"]}
                        />

                        <Input
                            placeholder="Actor (username)"
                            value={actor}
                            onChange={(e) => setActor(e.target.value)}
                            className="h-8 w-[180px]"
                        />

                        <div className="relative w-[260px]">
                            <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-3.5 text-text-muted pointer-events-none" />
                            <Input
                                placeholder={t("search.placeholder")}
                                value={query}
                                onChange={(e) => setQuery(e.target.value)}
                                className="h-8 pl-8"
                            />
                        </div>
                    </div>
                }
                right={
                    <div className="flex flex-wrap items-center gap-2">
                        <span className="text-xs text-text-secondary">
                            {subtitle}
                        </span>
                        <label className="ml-2 flex min-h-6 items-center gap-2 text-xs text-text-secondary">
                            Include global
                            <Switch checked={includeGlobal} onCheckedChange={setIncludeGlobal} />
                        </label>
                        <Button size="sm" variant="outline" onClick={() => handleExport("jsonl")}>
                            <Download className="size-3.5" />
                            JSONL
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => handleExport("csv")}>
                            <Download className="size-3.5" />
                            CSV
                        </Button>
                        <RefreshButton
                            loading={loading}
                            onClick={refresh}
                            iconOnly
                            aria-label="Refresh"
                        />
                    </div>
                }
            />

            {items && <InlineError error={error} onRetry={refresh} />}
            {!items && (
                <StateView state="loading" what="activities" error={error} onRetry={refresh} />
            )}
            {items && items.length === 0 && (
                <StateView state="empty"
                    icon={<Clock className="size-5" />}
                    title="No activities yet"
                    description="As users, agents, and the server do things, their actions appear here in real time."
                />
            )}
            {items && items.length > 0 && (
                <ActivityTable
                    items={items}
                    nextCursor={nextCursor}
                    loadingMore={loadingMore}
                    onLoadMore={loadMore}
                    onSelect={setSelected}
                />
            )}

            <ActivityDetailSheet
                item={selected}
                onOpenChange={(open) => {
                    if (!open) setSelected(null);
                }}
            />
        </PageBody>
    );
}
