import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import FormDialog from "@/components/FormDialog";
import PageShell from "@/components/PageShell";
import RoleHelpIcon from "@/components/RoleHelpIcon";
import RoleSelect from "@/components/RoleSelect";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
    type RoleChoice,
    type UserRow,
    deleteUser,
    listUsers,
    updateUser,
} from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useGlobalRoles } from "@/lib/useRoles";
import { useTableState } from "@/lib/useTableState";

import NewUserDialog from "./users/NewUserDialog";
import UserProjectsDialog from "./users/UserProjectsDialog";

const FILTERS = ["role"] as const;
const BY_NAME = { id: "username", desc: false };

const resetPasswordSchema = z.object({
    password: z.string().min(8, "Min 8 chars"),
});
type ResetPasswordValues = z.infer<typeof resetPasswordSchema>;

// AdminUsers is the /users admin surface: list / create / change-role /
// change-password / delete. Single-table view so admins can scan the
// whole roster without scrolling through cards.
export default function AdminUsers() {
    const queryClient = useQueryClient();
    const [createOpen, setCreateOpen] = useState(false);
    // By id, so that the open dialog shows what a change made of them.
    const [projectsOf, setProjectsOf] = useState<string | null>(null);
    const [pwOpen, setPwOpen] = useState<string | null>(null);
    const [pendingDelete, setPendingDelete] = useState<UserRow | null>(null);

    const pwForm = useForm<ResetPasswordValues>({
        resolver: zodResolver(resetPasswordSchema),
        defaultValues: { password: "" },
    });

    const {
        data: users,
        error,
        isFetching: loading,
        refetch,
    } = useQuery({
        queryKey: qk.adminUsers(),
        queryFn: () => listUsers(),
    });

    const { data: roles } = useGlobalRoles();
    function invalidateUsers() {
        return queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
    }

    const columns = useMemo(() => userColumns(roles, setProjectsOf, setPwOpen, setPendingDelete), [roles]);
    const state = useTableState(FILTERS, BY_NAME);

    async function confirmDelete() {
        if (!pendingDelete) return;
        await deleteUser(pendingDelete.id);
        toast.success(`Deleted ${pendingDelete.username}`);
        void invalidateUsers();
    }

    async function handlePasswordReset(v: ResetPasswordValues) {
        if (!pwOpen) return;
        await updateUser(pwOpen, { password: v.password });
        toast.success("Password updated; existing sessions revoked");
        setPwOpen(null);
        pwForm.reset();
    }

    const projectsUser = users?.find((u) => u.id === projectsOf);
    const countOf = (role: string) => (users ?? []).filter((u) => u.role === role).length;

    return (
        <>
            <PageShell
                title="Users"
                subtitle="Manage who can log in and what they can do"
                status={
                    users && (
                        <Badge>
                            {users.length} total, {countOf("admin")} admin, {countOf("operator")} operator
                        </Badge>
                    )
                }
                actions={
                    users && (
                        <Button size="sm" onClick={() => setCreateOpen(true)}>
                            <Plus />
                            New user
                        </Button>
                    )
                }
            >
                <DataTable<UserRow>
                    mode="complete"
                    id="users"
                    noun="user"
                    state={state}
                    columns={columns}
                    rows={users}
                    error={error}
                    refetch={refetch}
                    refreshing={loading}
                    refreshable
                    rowID={(u) => u.id}
                    search="Search users"
                    toolbar={<RoleHelpIcon roles={roles} />}
                    empty={
                        <StateView state="empty" title="No users" description="Create the first user via New user." />
                    }
                />
            </PageShell>

            {createOpen && <NewUserDialog roles={roles} onClose={() => setCreateOpen(false)} />}
            {projectsUser && <UserProjectsDialog user={projectsUser} onClose={() => setProjectsOf(null)} />}

            <Form {...pwForm}>
                <FormDialog
                    open={pwOpen !== null}
                    onOpenChange={(o) => !o && setPwOpen(null)}
                    title="Reset password"
                    description="All of the user's active sessions are invalidated."
                    submitLabel="Reset"
                    onSubmit={pwForm.handleSubmit(handlePasswordReset)}
                >
                    <FormRow
                        control={pwForm.control}
                        name="password"
                        label="New password"
                        description="Min 8 characters."
                    >
                        {(field) => <Input type="password" autoFocus {...field} />}
                    </FormRow>
                </FormDialog>
            </Form>

            <ConfirmDialog
                open={pendingDelete !== null}
                onOpenChange={(o) => !o && setPendingDelete(null)}
                title={`Delete user ${pendingDelete?.username}?`}
                description="Their refresh tokens are revoked and they can no longer log in."
                confirmLabel="Delete"
                destructive
                onConfirm={confirmDelete}
            />
        </>
    );
}

const userColumns = (
    roles: readonly RoleChoice[] | undefined,
    editProjects: (userID: string) => void,
    resetPassword: (userID: string) => void,
    remove: (user: UserRow) => void,
): CompleteColumn<UserRow>[] => [
    field("username", "Username", { primary: true }),
    field("role", "Global role", { filter: true, phone: "beside", cell: (u) => <UserRole user={u} roles={roles} /> }),
    {
        id: "projects",
        header: "Projects",
        phone: "below",
        search: (u) => u.projects.map((p) => p.name).join(" "),
        cell: (u) => (
            <Button
                variant="link"
                size="sm"
                className="h-auto max-w-80 justify-start px-0 text-left whitespace-normal"
                aria-label={`Projects of ${u.username}: ${projectsText(u)}`}
                onClick={() => editProjects(u.id)}
            >
                {projectsText(u)}
            </Button>
        ),
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "below",
        cell: (u) => (
            <div className="flex justify-end gap-1 max-md:justify-start">
                <Button variant="ghost" size="sm" onClick={() => resetPassword(u.id)}>
                    Reset password
                </Button>
                <Button variant="ghost" size="sm" className="text-danger hover:text-danger" onClick={() => remove(u)}>
                    <Trash2 />
                    Delete
                </Button>
            </div>
        ),
    },
];

function projectsText(u: UserRow): string {
    if (u.role === "admin") return "All";
    const names = u.projects.map((p) => p.name);
    if (u.other_projects > 0) names.push(`${u.other_projects} you cannot see`);
    return names.join(", ") || "None";
}

function UserRole({ user, roles }: { user: UserRow; roles: readonly RoleChoice[] | undefined }) {
    const queryClient = useQueryClient();
    const change = async (role: string) => {
        try {
            await updateUser(user.id, { role });
            toast.success(`Updated ${user.username} role`);
            void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
        } catch (e) {
            toast.error(`role: ${humanizeError(e)}`);
        }
    };
    return (
        <RoleSelect
            held
            size="sm"
            className="min-w-32"
            aria-label={`Role of ${user.username}`}
            value={user.role}
            roles={roles}
            onChange={(v) => void change(v)}
        />
    );
}
