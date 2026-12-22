import { useState } from "react";
import { Plus, ShieldCheck, Trash2 } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import Card from "../../../components/Card";
import FilterToolbar from "../../../components/FilterToolbar";
import Mono from "../../../components/Mono";
import { font, palette } from "../../../layout/theme";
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
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";

import CreateRoleDialog from "./CreateRoleDialog";
import EditRoleDialog from "./EditRoleDialog";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";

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
    const rows: RBACRoleSummary[] | null = rolesQuery.data ?? null;
    const permissions: RBACPermission[] = permissionsQuery.data ?? [];
    const loading = rolesQuery.isFetching || permissionsQuery.isFetching;
    const error = rolesQuery.error ?? permissionsQuery.error ?? null;

    function refresh() {
        void queryClient.invalidateQueries({ queryKey: qk.adminRoles() });
        void queryClient.invalidateQueries({ queryKey: qk.adminPermissions() });
    }

    async function openEdit(slug: string) {
        try {
            const r = await getRBACRole(slug);
            setEditing(r);
        } catch (e) {
            toast.error(`Couldn't open role: ${humanizeError(e)}`);
        }
    }

    async function confirmDelete() {
        if (!pendingDelete) return;
        await deleteRBACRole(pendingDelete.slug);
        toast.success("Role deleted");
        refresh();
    }

    return (
        <>
            <FilterToolbar
                count={rows ? `${rows.length} role${rows.length === 1 ? "" : "s"}` : null}
                onRefresh={() => refresh()}
                refreshLoading={loading}
                actions={
                    <Button size="sm" onClick={() => setCreateOpen(true)}>
                        <Plus className="size-3.5" />
                        New role
                    </Button>
                }
            />
            {rows && <InlineError error={error} onRetry={refresh} />}
            <Card flush>
                {rows === null ? (
                    <StateView state="loading" what="roles" error={rolesQuery.error} onRetry={refresh} />
                ) : rows.length === 0 ? (
                    <StateView state="empty"
                        icon={<ShieldCheck className="size-7" />}
                        title="No roles defined"
                        description="Builtin roles (viewer / operator / admin) ship with the server. Create custom roles to fit your team."
                    />
                ) : (
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead className="w-[180px]">Name</TableHead>
                                <TableHead className="w-[140px]">Slug</TableHead>
                                <TableHead>Slots</TableHead>
                                <TableHead className="w-[120px]">Type</TableHead>
                                <TableHead className="w-[80px]" />
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {rows.map((r) => (
                                <TableRow
                                    key={r.slug}
                                    className="cursor-pointer hover:bg-surface-hover"
                                    onClick={() => openEdit(r.slug)}
                                >
                                    <TableCell>
                                        <div style={{ fontWeight: 500 }}>{r.name}</div>
                                        {r.description && (
                                            <div
                                                style={{
                                                    color: palette.textMuted,
                                                    fontSize: font.size.xs,
                                                }}
                                            >
                                                {r.description}
                                            </div>
                                        )}
                                    </TableCell>
                                    <TableCell>
                                        <Mono>{r.slug}</Mono>
                                    </TableCell>
                                    <TableCell>
                                        <span className="text-text-muted text-xs">
                                            {[
                                                r.is_global ? "global" : null,
                                                r.is_project ? "project" : null,
                                            ]
                                                .filter(Boolean)
                                                .join(" · ")}
                                        </span>
                                    </TableCell>
                                    <TableCell>
                                        <Badge tone={r.is_builtin ? "info" : "neutral"}>
                                            {r.is_builtin ? "builtin" : "custom"}
                                        </Badge>
                                    </TableCell>
                                    <TableCell>
                                        {!r.is_builtin && (
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                className="h-auto px-2 py-1 text-destructive hover:text-destructive"
                                                aria-label={`Delete ${r.slug}`}
                                                onClick={(e) => {
                                                    e.stopPropagation();
                                                    setPendingDelete(r);
                                                }}
                                            >
                                                <Trash2 className="size-3.5" />
                                            </Button>
                                        )}
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
            </Card>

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
