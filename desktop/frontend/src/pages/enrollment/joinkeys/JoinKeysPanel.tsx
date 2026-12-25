import { type ReactNode, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { type T, useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type CreatedJoinKey, type JoinKey, getJoinPolicy, listJoinKeys, revokeJoinKey } from "@/lib/api";
import { isForbidden } from "@/lib/apiError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";

import StatusBadge from "../StatusBadge";
import JoinKeyDialog from "./JoinKeyDialog";
import { ending } from "./ending";
import NewJoinKeyDialog from "./NewJoinKeyDialog";
import { tagText } from "./words";

// JoinKeysPanel lists the join keys of the project: with one a new host joins by itself (#680).
export default function JoinKeysPanel() {
    const t = useT();
    const { id: projectID, slug } = useCurrentProject();
    const queryClient = useQueryClient();
    const [filter, setFilter] = useState<"active" | "all">("active");
    const [making, setMaking] = useState(false);
    const [made, setMade] = useState<CreatedJoinKey | null>(null);
    const [revoking, setRevoking] = useState<JoinKey | null>(null);

    const { data: policy } = useQuery({ queryKey: qk.joinPolicy(projectID), queryFn: () => getJoinPolicy(projectID) });
    const page = usePagedList(qk.joinKeys(projectID, filter), (cursor) => listJoinKeys(projectID, filter === "all", cursor));
    const soon = (page.items ?? []).filter((k) => Object.values(ending(k)).some(Boolean));
    const refresh = () => void queryClient.invalidateQueries({ queryKey: qk.joinKeys(projectID) });
    const columns = useMemo(() => columnsOf(t, setRevoking), [t]);

    async function revoke() {
        if (!revoking) return;
        await revokeJoinKey(projectID, revoking.key_id);
        toast.success(t("enrollment:joinKey.revoked"));
        refresh();
    }

    return (
        <>
            {policy && !policy.enabled && <SwitchedOff projectID={projectID} slug={slug} />}
            {soon.length > 0 && (
                <Alert tone="warning" className="mb-3" title={t("enrollment:joinKey.soon")}>
                    {t("enrollment:joinKey.soonHint", { keys: soon.map((k) => k.description || k.key_id).join(", ") })}
                </Alert>
            )}
            <Toolbar
                actions={
                    !isForbidden(page.error) && (
                        <Button size="sm" disabled={!policy?.enabled} onClick={() => setMaking(true)}>
                            <Plus className="size-3.5" />
                            {t("enrollment:joinKey.new")}
                        </Button>
                    )
                }
            >
                <ToggleGroup type="single" variant="outline" size="sm" value={filter} onValueChange={(v) => v && setFilter(v as "active" | "all")}>
                    <ToggleGroupItem value="active">{t("enrollment:list.active")}</ToggleGroupItem>
                    <ToggleGroupItem value="all">{t("enrollment:list.all")}</ToggleGroupItem>
                </ToggleGroup>
            </Toolbar>
            <DataTable<JoinKey>
                mode="server"
                id="join-keys"
                noun="join key"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(k) => k.key_id}
                empty={
                    <StateView
                        state="empty"
                        title={filter === "all" ? t("enrollment:joinKey.none") : t("enrollment:joinKey.noneActive")}
                        description={t("enrollment:joinKey.noneHint")}
                    />
                }
            />
            {making && policy && (
                <NewJoinKeyDialog
                    projectID={projectID}
                    search={policy.search}
                    onClose={() => setMaking(false)}
                    onMade={(key) => {
                        setMade(key);
                        refresh();
                    }}
                />
            )}
            <JoinKeyDialog made={made} onClose={() => setMade(null)} />
            <ConfirmDialog
                open={revoking !== null}
                onOpenChange={(o) => !o && setRevoking(null)}
                title={t("enrollment:joinKey.revokeTitle")}
                description={t("enrollment:joinKey.revokeWhy")}
                confirmLabel={t("common:actions.revoke")}
                destructive
                onConfirm={revoke}
            />
        </>
    );
}

function SwitchedOff({ projectID, slug }: { projectID: string; slug: string }) {
    const t = useT();
    const canChange = useAccess(projectID).can("projects:settings");
    return (
        <Alert
            className="mb-3"
            action={
                canChange && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={`/projects/${slug}/settings/general`}>{t("enrollment:joinKey.toSettings")}</Link>
                    </Button>
                )
            }
        >
            {t("enrollment:joinKey.off")}
        </Alert>
    );
}

const secondary = "text-text-secondary";

// What a key is limited to beyond number and end, in one cell: networks and tags.
function Limits({ of }: { of: JoinKey }) {
    const all = [...of.networks, ...of.tags.map(tagText)];
    return all.length === 0 ? "—" : <Mono>{all.join(" ")}</Mono>;
}

// Soon marks what is nearly over.
const Soon = ({ if: soon, children }: { if: boolean; children: ReactNode }) => <span className={soon ? "text-warning" : undefined}>{children}</span>;

const columnsOf = (t: T, revoke: (k: JoinKey) => void): ServerColumn<JoinKey>[] => [
    { id: "id", header: t("enrollment:joinKey.id"), primary: true, cell: (k) => <Mono>{k.key_id}</Mono> },
    { id: "description", header: t("enrollment:form.note"), phone: "below", className: `whitespace-normal ${secondary}`, cell: (k) => k.description || "—" },
    { id: "status", header: t("common:status.label"), phone: "beside", cell: (k) => <StatusBadge status={k.status === "pending" ? "active" : k.status} /> },
    { id: "uses", header: t("enrollment:joinKey.joined"), phone: "left", className: secondary, cell: (k) => <Soon if={ending(k).uses}>{`${k.uses}/${k.max_uses ?? "∞"}`}</Soon> },
    { id: "limits", header: t("enrollment:joinKey.limits"), phone: "below", className: `whitespace-normal ${secondary}`, cell: (k) => <Limits of={k} /> },
    { id: "expires", header: t("enrollment:list.expires"), phone: "right", className: secondary, cell: (k) => <Soon if={ending(k).time}>{k.expires_at ? <RelativeTime value={k.expires_at} /> : t("enrollment:joinKey.never")}</Soon> },
    {
        id: "actions",
        header: t("enrollment:list.actions"),
        actions: true,
        phone: "beside",
        cell: (k) =>
            k.status === "pending" && (
                <Button variant="ghost" size="icon-sm" className="text-danger hover:text-danger" aria-label={t("enrollment:list.revoke", { id: k.key_id })} onClick={() => revoke(k)}>
                    <Trash2 />
                </Button>
            ),
    },
];
