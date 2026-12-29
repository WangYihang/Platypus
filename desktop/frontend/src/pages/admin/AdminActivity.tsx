import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Clock } from "lucide-react";
import { useSearchParams } from "react-router-dom";

import Card from "@/components/Card";
import DataTable from "@/components/DataTable";
import PageShell from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { type ActivityItem, type ActivityOutcome, type ActivitySource, type ListActivitiesResponse, getServerActivity, listServerActivities } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import ActivityDetail from "../activities/ActivityDetail";
import { activityColumns } from "../activities/activityColumns";
import { withinToFrom } from "../activities/format";
import { useT } from "@/i18n";

const FILTERS = ["within", "category", "actor", "source", "outcome"] as const;

// AdminActivity is the activity of the server itself: sign-ins, accounts,
// rights and settings. ?entry= has one of it on top: messages link there.
export default function AdminActivity() {
    const t = useT();
    const [params, setParams] = useSearchParams();
    const entry = params.get("entry");
    const state = useTableState(FILTERS);
    const q = state.q.trim();
    const { filters } = state;
    const me = getSessionUser()?.username;
    const columns = useMemo(() => activityColumns(t, me).filter(({ id }) => id !== "scope" && id !== "token"), [t, me]);
    const page = usePagedList<ActivityItem, ListActivitiesResponse>(
        qk.serverActivities({ q, ...filters }),
        (cursor) =>
            listServerActivities({
                from: withinToFrom(filters.within[0]),
                category: [...filters.category],
                sources: filters.source as ActivitySource[],
                actor: filters.actor[0],
                outcome: filters.outcome[0] as ActivityOutcome | undefined,
                q,
                limit: 50,
                cursor,
                includeTotal: !cursor,
            }),
        { keepPrevious: true },
    );
    const close = () =>
        setParams((now) => {
            now.delete("entry");
            return now;
        });
    return (
        <PageShell title={t("layout:nav.activity")} subtitle={t("activities:serverSubtitle")}>
            {entry && <Entry key={entry} id={entry} onClose={close} />}
            <DataTable<ActivityItem>
                mode="server"
                id="server-events"
                noun="event"
                state={state}
                columns={columns}
                page={page}
                total={page.first?.total}
                totalCapped={page.first?.total_capped}
                rowID={(it) => String(it.id)}
                detail={(it) => <ActivityDetail item={it} />}
                search={t("activities:search.placeholder")}
                empty={<StateView state="empty" icon={<Clock />} title={t("activities:none")} />}
            />
        </PageShell>
    );
}

// Entry is the one a message is about.
function Entry({ id, onClose }: { id: string; onClose: () => void }) {
    const t = useT();
    const { data, error, isPending, refetch } = useQuery({ queryKey: qk.serverActivity(id), queryFn: async () => (await getServerActivity(id)) ?? null });
    return (
        <Card
            data-testid="activity-entry"
            header={t("activities:entry", { id })}
            actions={
                <Button size="sm" variant="ghost" onClick={onClose}>
                    {t("common:actions.close")}
                </Button>
            }
        >
            {isPending || error ? (
                <StateView state="loading" error={error} onRetry={refetch} />
            ) : data ? (
                <ActivityDetail item={data} withAction />
            ) : (
                <StateView state="empty" icon={<Clock />} title={t("activities:entryGone")} description={t("activities:entryGoneWhy")} />
            )}
        </Card>
    );
}
