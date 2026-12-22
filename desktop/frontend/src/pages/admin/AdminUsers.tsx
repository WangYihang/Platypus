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
import OptionSelect from "@/components/OptionSelect";
import PageShell from "@/components/PageShell";
import RoleHelpIcon from "@/components/RoleHelpIcon";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
    type UserRow,
    createUser,
    deleteUser,
    listRBACRoles,
    listUsers,
    updateUser,
} from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

// Fallback role list used before the dynamic /admin/roles fetch
// resolves, and as the dropdown contents on a network failure. Always
// includes the three builtins so the page never renders an empty
// Select. A custom role added via /admin/access-control surfaces in
// the dropdown on the next page mount.
const DEFAULT_ROLES = ["admin", "operator", "viewer"] as const;

const FILTERS = ["role"] as const;
const BY_NAME = { id: "username", desc: false };

const createUserSchema = z.object({
    username: z.string().min(1, "username is required"),
    password: z.string().min(8, "Min 8 chars"),
    role: z.string().min(1, "role is required"),
});
type CreateUserValues = z.infer<typeof createUserSchema>;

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
    const [pwOpen, setPwOpen] = useState<string | null>(null);
    const [pendingDelete, setPendingDelete] = useState<UserRow | null>(null);

    const createForm = useForm<CreateUserValues>({
        resolver: zodResolver(createUserSchema),
        defaultValues: { username: "", password: "", role: "operator" },
    });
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

    // Dynamic role catalogue. Falls back to the three builtins until
    // /admin/roles?is_global=true resolves so the dropdown is always
    // populated. A failure stays silent — admins shouldn't see noise on
    // a transient hiccup; the user list itself surfaces the same
    // errors.
    const { data: roleOptionsData } = useQuery({
        queryKey: qk.adminRoles(),
        queryFn: () => listRBACRoles({ isGlobal: true }),
    });
    function invalidateUsers() {
        return queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
    }

    const roleSlugs = useMemo(
        (): readonly string[] => (roleOptionsData?.length ? roleOptionsData.map((r) => r.slug) : DEFAULT_ROLES),
        [roleOptionsData],
    );
    const columns = useMemo(() => userColumns(roleSlugs, setPwOpen, setPendingDelete), [roleSlugs]);
    const state = useTableState(FILTERS, BY_NAME);

    async function handleCreate(v: CreateUserValues) {
        await createUser(v.username, v.password, v.role);
        toast.success(`Created ${v.username}`);
        setCreateOpen(false);
        createForm.reset();
        void invalidateUsers();
    }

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
                    toolbar={<RoleHelpIcon />}
                    empty={
                        <StateView state="empty" title="No users" description="Create the first user via New user." />
                    }
                />
            </PageShell>

            <Form {...createForm}>
                <FormDialog
                    open={createOpen}
                    onOpenChange={setCreateOpen}
                    title="New user"
                    description="The user can change their own password after logging in."
                    submitLabel="Create"
                    onSubmit={createForm.handleSubmit(handleCreate)}
                >
                    <FormRow control={createForm.control} name="username" label="Username">
                        {(field) => <Input autoFocus {...field} />}
                    </FormRow>
                    <FormRow
                        control={createForm.control}
                        name="password"
                        label="Initial password"
                        description="Min 8 characters."
                    >
                        {(field) => <Input type="password" {...field} />}
                    </FormRow>
                    <FormRow control={createForm.control} name="role" label="Role">
                        {(field) => <OptionSelect options={roleSlugs} {...field} />}
                    </FormRow>
                </FormDialog>
            </Form>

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
    roles: readonly string[],
    resetPassword: (userID: string) => void,
    remove: (user: UserRow) => void,
): CompleteColumn<UserRow>[] => [
    field("username", "Username", { primary: true }),
    field("role", "Role", { filter: true, phone: "beside", cell: (u) => <UserRole user={u} roles={roles} /> }),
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

function UserRole({ user, roles }: { user: UserRow; roles: readonly string[] }) {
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
        <OptionSelect
            size="sm"
            className="min-w-32"
            aria-label={`Role of ${user.username}`}
            value={user.role}
            options={roles}
            onChange={(v) => void change(v)}
        />
    );
}
