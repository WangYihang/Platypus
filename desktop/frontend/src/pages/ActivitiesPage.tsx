import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Clock, Download } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import DataTable from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type ActivityItem,
    type ActivityOutcome,
    type ActivitySource,
    type ListActivitiesOpts,
    type ListActivitiesResponse,
    exportProjectActivitiesBlob,
    listAccountPATs,
    listProjectActivities,
} from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import ActivityDetail from "./activities/ActivityDetail";
import { ACTIVITY_FILTERS, activityColumns } from "./activities/activityColumns";
import { withinToFrom } from "./activities/format";

// ActivitiesPage is the project's activity log. An event opens the rest
// of its record beneath its row.
export default function ActivitiesPage() {
    const project = useCurrentProject();
    const { t } = useTranslation("activities");
    const state = useTableState(ACTIVITY_FILTERS);
    const { q, filters } = state;
    const me = getSessionUser()?.username;
    // A link from one of the user's tokens or AI agents: its name.
    const tokenID = filters.token[0];
    const tokens = useQuery({
        queryKey: qk.accountPATs(true),
        queryFn: () => listAccountPATs(true),
        enabled: !!tokenID,
    });
    const tokenName = tokens.data?.find((x) => x.token_id === tokenID)?.name;
    const columns = useMemo(() => activityColumns(me, tokenID, tokenName), [me, tokenID, tokenName]);

    // "Last 24 hours" is measured when a page is asked for, so a refresh
    // moves on with the clock.
    const query = (): ListActivitiesOpts => ({
        from: withinToFrom(filters.within[0]),
        category: [...filters.category],
        sources: filters.source as ActivitySource[],
        actor: filters.actor[0],
        outcome: filters.outcome[0] as ActivityOutcome | undefined,
        token: tokenID,
        q: q.trim(),
        includeGlobal: filters.scope.includes("all"),
    });
    const page = usePagedList<ActivityItem, ListActivitiesResponse>(
        qk.activities(project.id, { q: q.trim(), ...filters }),
        (cursor) => listProjectActivities(project.id, { ...query(), limit: 50, cursor, includeTotal: !cursor }),
        { keepPrevious: true },
    );

    const download = async (format: "jsonl" | "csv") => {
        try {
            const blob = await exportProjectActivitiesBlob(project.id, { ...query(), format });
            const url = URL.createObjectURL(blob);
            const a = document.createElement("a");
            a.href = url;
            a.download = `activities-${project.slug}.${format}`;
            a.click();
            URL.revokeObjectURL(url);
            toast.success(`Exported events as ${format.toUpperCase()}`);
        } catch (e) {
            toast.error(`export: ${humanizeError(e)}`);
        }
    };

    return (
        <PageBody>
            <DataTable<ActivityItem>
                key={project.id}
                mode="server"
                id="events"
                noun="event"
                state={state}
                columns={columns}
                page={page}
                total={page.first?.total}
                totalCapped={page.first?.total_capped}
                rowID={(it) => String(it.id)}
                detail={(it) => <ActivityDetail item={it} />}
                search={t("search.placeholder")}
                refreshable
                toolbar={(["jsonl", "csv"] as const).map((format) => (
                    <Button
                        key={format}
                        size="sm"
                        variant="outline"
                        aria-label={`Export ${format.toUpperCase()}`}
                        onClick={() => void download(format)}
                    >
                        <Download />
                        {format.toUpperCase()}
                    </Button>
                ))}
                empty={
                    <StateView
                        state="empty"
                        icon={<Clock />}
                        title="No events yet"
                        description="As users, agents, and the server do things, their actions appear here."
                    />
                }
            />
        </PageBody>
    );
}
