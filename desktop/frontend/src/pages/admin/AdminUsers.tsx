import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import FormDialog from "@/components/FormDialog";
import PageShell from "@/components/PageShell";
import RoleHelpIcon from "@/components/RoleHelpIcon";
import RoleSelect from "@/components/RoleSelect";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
    type RoleChoice,
    type UserRow,
    deleteUser,
    listUsers,
    removeSecondFactorOf,
    updateUser,
} from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useGlobalRoles } from "@/lib/useRoles";
import { useTableState } from "@/lib/useTableState";

import NewUserDialog from "./users/NewUserDialog";
import UserProjectsDialog from "./users/UserProjectsDialog";
import { type T, t, translated, useT } from "@/i18n";

const FILTERS = ["role", "second_factor"] as const;
const BY_NAME = { id: "username", desc: false };

const resetPasswordSchema = z.object({
    password: z.string().min(8, { error: () => t("common:password.min") }),
});
type ResetPasswordValues = z.infer<typeof resetPasswordSchema>;

// AdminUsers is the /users admin surface: list / create / change-role /
// change-password / delete. Single-table view so admins can scan the
// whole roster without scrolling through cards.
export default function AdminUsers() {
    const t = useT();
    const queryClient = useQueryClient();
    const [createOpen, setCreateOpen] = useState(false);
    // By id, so that the open dialog shows what a change made of them.
    const [projectsOf, setProjectsOf] = useState<string | null>(null);
    const [pwOpen, setPwOpen] = useState<string | null>(null);
    const [pendingDelete, setPendingDelete] = useState<UserRow | null>(null);
    const [lostPhone, setLostPhone] = useState<UserRow | null>(null);

    const pwForm = useForm<ResetPasswordValues>({
        resolver: zodResolver(resetPasswordSchema),
        defaultValues: { password: "" },
    });

    const {
        data: users,
        error,
        refetch,
    } = useQuery({
        queryKey: qk.adminUsers(),
        queryFn: () => listUsers(),
    });

    const { data: roles } = useGlobalRoles();
    function invalidateUsers() {
        return queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
    }

    const columns = useMemo(() => userColumns(t, roles, { editProjects: setProjectsOf, resetPassword: setPwOpen, removeFactor: setLostPhone, remove: setPendingDelete }), [t, roles]);
    const state = useTableState(FILTERS, BY_NAME);

    async function confirmDelete() {
        if (!pendingDelete) return;
        await deleteUser(pendingDelete.id);
        toast.success(t("admin:users.delete.done", { user: pendingDelete.username }));
        void invalidateUsers();
    }

    async function confirmRemoveFactor() {
        if (!lostPhone) return;
        await removeSecondFactorOf(lostPhone.id);
        toast.success(t("admin:users.secondFactor.removed", { user: lostPhone.username }));
        void invalidateUsers();
    }

    async function handlePasswordReset(v: ResetPasswordValues) {
        if (!pwOpen) return;
        await updateUser(pwOpen, { password: v.password });
        toast.success(t("admin:users.reset.done"));
        setPwOpen(null);
        pwForm.reset();
    }

    const projectsUser = users?.find((u) => u.id === projectsOf);
    const countOf = (role: string) => (users ?? []).filter((u) => u.role === role).length;

    return (
        <>
            <PageShell
                title={t("layout:nav.users")}
                subtitle={t("admin:users.subtitle")}
                status={
                    users && (
                        <Badge>
                            {t("admin:users.counts", {
                                n: users.length,
                                admins: countOf("admin"),
                                operators: countOf("operator"),
                            })}
                        </Badge>
                    )
                }
                actions={
                    users && (
                        <Button size="sm" onClick={() => setCreateOpen(true)}>
                            <Plus />
                            {t("admin:users.new.title")}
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
                    rowID={(u) => u.id}
                    search={t("admin:users.search")}
                    toolbar={<RoleHelpIcon roles={roles} />}
                    empty={
                        <StateView state="empty" title={t("admin:users.none")} description={t("admin:users.noneHint")} />
                    }
                />
            </PageShell>

            {createOpen && <NewUserDialog roles={roles} onClose={() => setCreateOpen(false)} />}
            {projectsUser && <UserProjectsDialog user={projectsUser} onClose={() => setProjectsOf(null)} />}

            <Form {...pwForm}>
                <FormDialog
                    open={pwOpen !== null}
                    onOpenChange={(o) => !o && setPwOpen(null)}
                    title={t("admin:users.reset.title")}
                    description={t("admin:users.reset.description")}
                    submitLabel={t("admin:users.reset.do")}
                    onSubmit={pwForm.handleSubmit(handlePasswordReset)}
                >
                    <FormRow
                        control={pwForm.control}
                        name="password"
                        label={t("admin:users.reset.password")}
                        description={t("common:password.hint")}
                    >
                        {(field) => <Input type="password" autoFocus {...field} />}
                    </FormRow>
                </FormDialog>
            </Form>

            <ConfirmDialog
                open={pendingDelete !== null}
                onOpenChange={(o) => !o && setPendingDelete(null)}
                title={t("admin:users.delete.title", { user: pendingDelete?.username ?? "" })}
                description={t("admin:users.delete.description")}
                confirmLabel={t("common:actions.delete")}
                destructive
                onConfirm={confirmDelete}
            />

            <ConfirmDialog
                open={lostPhone !== null}
                onOpenChange={(o) => !o && setLostPhone(null)}
                title={t("admin:users.secondFactor.title", { user: lostPhone?.username ?? "" })}
                description={t("admin:users.secondFactor.description", { user: lostPhone?.username ?? "" })}
                confirmLabel={t("common:actions.remove")}
                destructive
                onConfirm={confirmRemoveFactor}
            >
                <Alert tone="warning">{t("admin:users.secondFactor.whoAsks", { user: lostPhone?.username ?? "" })}</Alert>
            </ConfirmDialog>
        </>
    );
}

interface Actions {
    editProjects: (userID: string) => void;
    resetPassword: (userID: string) => void;
    removeFactor: (user: UserRow) => void;
    remove: (user: UserRow) => void;
}

const userColumns = (
    t: T,
    roles: readonly RoleChoice[] | undefined,
    { editProjects, resetPassword, removeFactor, remove }: Actions,
): CompleteColumn<UserRow>[] => [
    field("username", t("common:labels.username"), { primary: true }),
    { ...field("role", t("admin:users.globalRole"), { phone: "beside", cell: (u) => <UserRole user={u} roles={roles} /> }), filter: { values: (u) => [u.role], label: (role) => translated("common:roles", role, role) } },
    {
        id: "projects",
        header: t("layout:nav.projects"),
        phone: "below",
        search: (u) => u.projects.map((p) => p.name).join(" "),
        cell: (u) => (
            <Button
                variant="link"
                size="sm"
                className="h-auto max-w-80 justify-start px-0 text-left whitespace-normal"
                aria-label={t("admin:users.projects.button", { user: u.username, projects: projectsText(t, u) })}
                onClick={() => editProjects(u.id)}
            >
                {projectsText(t, u)}
            </Button>
        ),
    },
    {
        ...field("second_factor", t("common:secondFactor.name"), {
            phone: "below",
            filter: true,
            text: (u) => (u.second_factor ? "on" : "off"),
            label: (v) => t(v === "on" ? "common:secondFactor.on" : "common:secondFactor.off"),
        }),
        cell: (u) => (
            <span className="inline-flex items-center gap-2">
                <span className="md:hidden">{t("common:secondFactor.name")}</span>
                {u.second_factor ? <Badge tone="success">{t("common:secondFactor.on")}</Badge> : t("common:secondFactor.off")}
            </span>
        ),
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (u) => (
            <div className="flex justify-end gap-1 max-md:justify-start">
                {/* One's own takes a code, on the account page. */}
                {u.second_factor && u.id !== getSessionUser()?.id && (
                    <Button variant="ghost" size="sm" onClick={() => removeFactor(u)}>
                        {t("admin:users.secondFactor.do")}
                    </Button>
                )}
                <Button variant="ghost" size="sm" onClick={() => resetPassword(u.id)}>
                    {t("admin:users.reset.title")}
                </Button>
                <Button variant="ghost" size="sm" className="text-danger hover:text-danger" onClick={() => remove(u)}>
                    <Trash2 />
                    {t("common:actions.delete")}
                </Button>
            </div>
        ),
    },
];

function projectsText(t: T, u: UserRow): string {
    if (u.role === "admin") return t("admin:users.projects.all");
    const names = u.projects.map((p) => p.name);
    if (u.other_projects > 0) names.push(t("admin:users.projects.notSeen", { n: u.other_projects }));
    return names.join(t("common:comma")) || t("admin:users.projects.noneOf");
}

function UserRole({ user, roles }: { user: UserRow; roles: readonly RoleChoice[] | undefined }) {
    const queryClient = useQueryClient();
    const change = async (role: string) => {
        try {
            await updateUser(user.id, { role });
            toast.success(t("admin:users.role.saved", { user: user.username }));
            void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
        } catch (e) {
            toast.error(t("admin:users.role.error", { error: humanizeError(e) }));
        }
    };
    return (
        <RoleSelect
            held
            size="sm"
            className="min-w-32"
            aria-label={t("admin:users.role.of", { user: user.username })}
            value={user.role}
            roles={roles}
            onChange={(v) => void change(v)}
        />
    );
}
