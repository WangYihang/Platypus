import { useCallback, useMemo, useState } from "react";
import { Plus, ShieldCheck, Trash2 } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Toolbar from "../../../components/Toolbar";
import Mono from "../../../components/Mono";
import { humanizeError } from "../../../lib/humanizeError";
import {
    type RBACPermission,
    type RBACRole,
    type RBACRoleSummary,
    deleteRBACRole,
    getRBACRole,
    listRBACPermissions,
    listRBACRoles,
} from "../../../lib/api";
import { qk } from "../../../lib/queryKeys";
import { Button } from "@/components/ui/button";

import CreateRoleDialog from "./CreateRoleDialog";
import EditRoleDialog from "./EditRoleDialog";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import { FIXED_TABLE } from "@/lib/useTableState";
import { type T, translated, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

export default function RolesTab() {
    const t = useT();
    const queryClient = useQueryClient();
    const [createOpen, setCreateOpen] = useState(false);
    const [editing, setEditing] = useState<RBACRole | null>(null);
    const [pendingDelete, setPendingDelete] = useState<RBACRoleSummary | null>(null);

    const rolesQuery = useQuery({
        queryKey: qk.adminRoles(),
        queryFn: () => listRBACRoles(),
    });
    const permissionsQuery = useQuery({
        queryKey: qk.adminPermissions(),
        queryFn: () => listRBACPermissions(),
    });
    const permissions: RBACPermission[] = permissionsQuery.data ?? [];
    const error = rolesQuery.error ?? permissionsQuery.error ?? null;

    function refresh() {
        void queryClient.invalidateQueries({ queryKey: qk.adminRoles() });
        void queryClient.invalidateQueries({ queryKey: qk.adminPermissions() });
    }

    const openEdit = useCallback(async (slug: string) => {
        try {
            const r = await getRBACRole(slug);
            setEditing(r);
        } catch (e) {
            toast.error(t("admin:access.role.openFailed", { error: humanizeError(e) }));
        }
    }, [t]);
    const columns = useMemo(() => roleColumns(t, openEdit, setPendingDelete), [t, openEdit]);

    async function confirmDelete() {
        if (!pendingDelete) return;
        await deleteRBACRole(pendingDelete.slug);
        toast.success(t("admin:access.role.deleted"));
        refresh();
    }

    return (
        <>
            <Toolbar
                actions={
                    <Button size="sm" onClick={() => setCreateOpen(true)}>
                        <Plus className="size-3.5" />
                        {t("admin:access.role.new")}
                    </Button>
                }
            />
            <DataTable<RBACRoleSummary>
                mode="complete"
                id="roles"
                noun="role"
                state={FIXED_TABLE}
                columns={columns}
                rows={rolesQuery.data}
                error={error}
                refetch={refresh}
                rowID={(r) => r.slug}
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title={t("admin:access.role.none")}
                        description={t("admin:access.role.noneHint")}
                    />
                }
            />

            <CreateRoleDialog
                open={createOpen}
                onOpenChange={(o) => {
                    setCreateOpen(o);
                    if (!o) refresh();
                }}
                permissions={permissions}
            />
            <EditRoleDialog
                role={editing}
                onOpenChange={(o) => {
                    if (!o) {
                        setEditing(null);
                        refresh();
                    }
                }}
                permissions={permissions}
            />

            <ConfirmDialog
                open={pendingDelete !== null}
                onOpenChange={(o) => !o && setPendingDelete(null)}
                title={t("admin:access.role.delete")}
                description={
                    <Trans
                        k="admin:access.role.deleteNote"
                        values={{ role: pendingDelete?.slug ?? "" }}
                        parts={{ mono: <Mono /> }}
                    />
                }
                confirmLabel={t("common:actions.delete")}
                destructive
                onConfirm={confirmDelete}
            />
        </>
    );
}

const roleColumns = (
    t: T,
    edit: (slug: string) => void,
    remove: (role: RBACRoleSummary) => void,
): CompleteColumn<RBACRoleSummary>[] => [
    {
        id: "name",
        header: t("common:labels.name"),
        primary: true,
        cell: (r) => (
            <Button variant="link" className="h-auto p-0 text-text-primary" onClick={() => edit(r.slug)}>
                {translated("common:roles", r.slug, r.name)}
            </Button>
        ),
    },
    {
        id: "description",
        header: t("common:labels.description"),
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        cell: (r) => r.description || "—",
    },
    { id: "slug", header: t("common:labels.slug"), phone: "left", cell: (r) => <Mono>{r.slug}</Mono> },
    {
        id: "slots",
        header: t("admin:access.role.slots"),
        phone: "right",
        className: "text-text-secondary",
        cell: (r) => [r.is_global && t("admin:access.role.slot.global"), r.is_project && t("admin:access.role.slot.project")].filter(Boolean).join(" · "),
    },
    {
        id: "type",
        header: t("admin:access.role.type"),
        phone: "beside",
        cell: (r) => (
            <Badge tone={r.is_builtin ? "info" : "neutral"}>
                {r.is_builtin ? t("admin:access.role.builtin") : t("admin:access.role.custom")}
            </Badge>
        ),
    },
    {
        id: "actions",
        header: t("common:labels.actions"),
        actions: true,
        phone: "beside",
        cell: (r) =>
            !r.is_builtin && (
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    aria-label={t("admin:access.role.deleteOne", { role: r.slug })}
                    onClick={() => remove(r)}
                >
                    <Trash2 />
                </Button>
            ),
    },
];
