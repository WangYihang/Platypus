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

export default function RolesTab() {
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
    const loading = rolesQuery.isFetching || permissionsQuery.isFetching;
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
            toast.error(`Couldn't open role: ${humanizeError(e)}`);
        }
    }, []);
    const columns = useMemo(() => roleColumns(openEdit, setPendingDelete), [openEdit]);

    async function confirmDelete() {
        if (!pendingDelete) return;
        await deleteRBACRole(pendingDelete.slug);
        toast.success("Role deleted");
        refresh();
    }

    return (
        <>
            <Toolbar
                onRefresh={() => refresh()}
                refreshing={loading}
                actions={
                    <Button size="sm" onClick={() => setCreateOpen(true)}>
                        <Plus className="size-3.5" />
                        New role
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
                        title="No roles defined"
                        description="Builtin roles (viewer / operator / admin) ship with the server. Create custom roles to fit your team."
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
                title="Delete role?"
                description={
                    <>
                        <Mono>{pendingDelete?.slug}</Mono> will be removed. This fails while any user or
                        project member still has the role.
                    </>
                }
                confirmLabel="Delete"
                destructive
                onConfirm={confirmDelete}
            />
        </>
    );
}

const roleColumns = (
    edit: (slug: string) => void,
    remove: (role: RBACRoleSummary) => void,
): CompleteColumn<RBACRoleSummary>[] => [
    {
        id: "name",
        header: "Name",
        primary: true,
        cell: (r) => (
            <Button variant="link" className="h-auto p-0 text-text-primary" onClick={() => edit(r.slug)}>
                {r.name}
            </Button>
        ),
    },
    {
        id: "description",
        header: "Description",
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        cell: (r) => r.description || "—",
    },
    { id: "slug", header: "Slug", phone: "left", cell: (r) => <Mono>{r.slug}</Mono> },
    {
        id: "slots",
        header: "Slots",
        phone: "right",
        className: "text-text-secondary",
        cell: (r) => [r.is_global && "global", r.is_project && "project"].filter(Boolean).join(" · "),
    },
    {
        id: "type",
        header: "Type",
        phone: "beside",
        cell: (r) => (
            <Badge tone={r.is_builtin ? "info" : "neutral"}>{r.is_builtin ? "builtin" : "custom"}</Badge>
        ),
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "beside",
        cell: (r) =>
            !r.is_builtin && (
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    aria-label={`Delete ${r.slug}`}
                    onClick={() => remove(r)}
                >
                    <Trash2 />
                </Button>
            ),
    },
];
