import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { lazyDialog } from "@/components/lazyPart";
import { field } from "@/components/tableField";
import PageShell from "@/components/PageShell";
import RoleHelpIcon from "@/components/RoleHelpIcon";
import RoleSelect from "@/components/RoleSelect";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
    type RoleChoice,
    type UserRow,
    deleteUser,
    listUsers,
    updateUser,
} from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useGlobalRoles } from "@/lib/useRoles";
import { useTableState } from "@/lib/useTableState";

import LinkDialog, { type MadeLink } from "./users/LinkDialog";
import OpenLinks from "./users/OpenLinks";
import RemovePasskeysDialog from "./users/RemovePasskeysDialog";
import RemoveFactorDialog from "./users/RemoveFactorDialog";
import { type T, t, translated, useT, withTexts } from "@/i18n";
import { personName } from "@/lib/personName";

const NewUserDialog = lazyDialog(withTexts(() => import("./users/NewUserDialog"), "admin"));
const ResetPasswordDialog = lazyDialog(withTexts(() => import("./users/ResetPasswordDialog"), "admin"));
const UserProjectsDialog = lazyDialog(withTexts(() => import("./users/UserProjectsDialog"), "admin"));

const FILTERS = ["role", "second_factor"] as const;
const BY_NAME = { id: "username", desc: false };

// AdminUsers is the /users admin surface: list / create / change-role /
// change-password / delete, and the links that nobody has used yet. Single-table view so admins can scan the
// whole roster without scrolling through cards.
export default function AdminUsers() {
    const t = useT();
    const queryClient = useQueryClient();
    const [createOpen, setCreateOpen] = useState(false);
    // By id, so that the open dialog shows what a change made of them.
    const [projectsOf, setProjectsOf] = useState<string | null>(null);
    const [resetFor, setResetFor] = useState<UserRow | null>(null);
    const [link, setLink] = useState<MadeLink | null>(null);
    const [pendingDelete, setPendingDelete] = useState<UserRow | null>(null);
    const [lostPhone, setLostPhone] = useState<UserRow | null>(null);
    const [lostPasskeys, setLostPasskeys] = useState<UserRow | null>(null);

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

    const columns = useMemo(() => userColumns(t, roles, { editProjects: setProjectsOf, resetPassword: setResetFor, removeFactor: setLostPhone, removePasskeys: setLostPasskeys, remove: setPendingDelete }), [t, roles]);
    const state = useTableState(FILTERS, BY_NAME);

    async function confirmDelete() {
        if (!pendingDelete) return;
        await deleteUser(pendingDelete.id);
        toast.success(t("admin:users.delete.done", { user: pendingDelete.username }));
        void invalidateUsers();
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
                <OpenLinks roles={roles} />
            </PageShell>

            {createOpen && <NewUserDialog roles={roles} onClose={() => setCreateOpen(false)} onLink={setLink} />}
            {lostPhone && <RemoveFactorDialog user={lostPhone} onClose={() => setLostPhone(null)} />}
            {lostPasskeys && <RemovePasskeysDialog user={lostPasskeys} onClose={() => setLostPasskeys(null)} />}
            {resetFor && <ResetPasswordDialog user={resetFor} onClose={() => setResetFor(null)} onLink={setLink} />}
            {link && <LinkDialog link={link} onClose={() => setLink(null)} />}
            {projectsUser && <UserProjectsDialog user={projectsUser} onClose={() => setProjectsOf(null)} />}

            <ConfirmDialog
                open={pendingDelete !== null}
                onOpenChange={(o) => !o && setPendingDelete(null)}
                title={t("admin:users.delete.title", { user: pendingDelete?.username ?? "" })}
                description={t("admin:users.delete.description")}
                confirmLabel={t("common:actions.delete")}
                destructive
                onConfirm={confirmDelete}
            />
        </>
    );
}

interface Actions {
    editProjects: (userID: string) => void;
    resetPassword: (user: UserRow) => void;
    removeFactor: (user: UserRow) => void;
    removePasskeys: (user: UserRow) => void;
    remove: (user: UserRow) => void;
}

const userColumns = (
    t: T,
    roles: readonly RoleChoice[] | undefined,
    { editProjects, resetPassword, removeFactor, removePasskeys, remove }: Actions,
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
        id: "joined_by_link",
        header: t("admin:users.joined.title"),
        phone: "below",
        sort: (u) => joinedText(t, u),
        search: (u) => joinedText(t, u),
        className: "text-text-secondary",
        cell: (u) => joinedText(t, u) ?? <span className="max-md:hidden">—</span>,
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
                {!!u.passkeys && u.id !== getSessionUser()?.id && (
                    <Button variant="ghost" size="sm" onClick={() => removePasskeys(u)}>
                        {t("admin:users.passkeys.do")}
                    </Button>
                )}
                <Button variant="ghost" size="sm" onClick={() => resetPassword(u)}>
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

function joinedText(t: T, u: UserRow): string | undefined {
    return u.joined_by_link && t("admin:users.joined.link", { user: personName(t, u.joined_by_link.made_by) });
}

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
