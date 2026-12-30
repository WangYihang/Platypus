import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQuery } from "@tanstack/react-query";

import AccessEnds, { useAccessEnds } from "@/components/AccessEnds";
import EndDialog from "@/components/EndDialog";
import HostsDialog from "@/components/HostsDialog";
import HostLimitText from "@/components/HostLimitText";
import ConfirmDialog from "@/components/ConfirmDialog";
import ConfirmIdentity from "@/components/ConfirmIdentity";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import RoleHelpIcon from "@/components/RoleHelpIcon";
import RoleSelect from "@/components/RoleSelect";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
    type ProjectMember,
    type RoleChoice,
    addProjectMember,
    listProjectMembers,
    removeProjectMember,
} from "@/lib/api";
import { useCurrentProject } from "@/layout/ProjectShell";
import { getSessionUser } from "@/lib/auth";
import { cn } from "@/lib/cn";
import { limitText } from "@/lib/hostLimit";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { clockTime, fromNowAhead } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { roleName, useMemberChange, useProjectRoles } from "@/lib/useRoles";
import { useTableState } from "@/lib/useTableState";

import AddMemberDialog from "./AddMemberDialog";
import { memberRemovalWarning } from "./memberWarnings";
import { type T, translated, useT } from "@/i18n";

const FILTERS = ["role"] as const;
// Custom roles may have long names, wider than a phone.
const WRAP = "whitespace-normal wrap-anywhere";
const BY_NAME = { id: "username", desc: false };

// ProjectMembers is who may use the project, and with which role. Whoever
// may change the project's settings adds, changes and removes members.
export default function ProjectMembers() {
    const t = useT();
    const project = useCurrentProject();
    const memberChange = useMemberChange();
    const { data: roles } = useProjectRoles(project.id);
    const [addOpen, setAddOpen] = useState(false);
    const [pendingRemove, setPendingRemove] = useState<ProjectMember | null>(null);
    const [moveEnd, setMoveEnd] = useState<ProjectMember | null>(null);
    const [hostsOf, setHostsOf] = useState<ProjectMember | null>(null);

    const {
        data: members,
        error,
        refetch,
    } = useQuery({
        queryKey: qk.members(project.id),
        queryFn: () => listProjectMembers(project.id),
    });

    async function confirmRemove() {
        if (!pendingRemove) return;
        await memberChange(
            project.id,
            removeProjectMember(project.id, pendingRemove.user_id),
            t("settings:members.removed", { user: pendingRemove.username }),
        );
    }

    const access = useAccess(project.id);
    const canManage = access.can("projects:settings");
    const columns = useMemo(
        () => (canManage ? managedColumns(t, project.id, roles, { hosts: setHostsOf, end: setMoveEnd, remove: setPendingRemove }) : memberColumns(t, roles)),
        [t, canManage, project.id, roles],
    );
    const state = useTableState(FILTERS, BY_NAME);
    const me = getSessionUser();
    const ownEnd = me?.role === "admin" ? undefined : members?.find((m) => m.user_id === me?.id)?.ends_at;

    return (
        <>
            <div className="grid gap-4">
                <Toolbar
                    actions={
                        canManage && (
                            <Button size="sm" onClick={() => setAddOpen(true)}>
                                <Plus />
                                {t("settings:members.add")}
                            </Button>
                        )
                    }
                >
                    {members && <RoleCounts members={members} roles={roles} />}
                </Toolbar>
                {members && access.known && !canManage && <Alert>{t("settings:members.need", { why: access.need("projects:settings") })}</Alert>}
                <DataTable<ProjectMember>
                    mode="complete"
                    id="members"
                    noun="member"
                    state={state}
                    columns={columns}
                    rows={members}
                    error={error}
                    refetch={refetch}
                    rowID={(m) => m.user_id}
                    search={t("settings:members.search")}
                    toolbar={<RoleHelpIcon roles={roles} />}
                    empty={<NoMembers canAdd={canManage} />}
                />
            </div>

            {addOpen && <AddMemberDialog project={project} members={members} roles={roles} maxEnd={ownEnd} onClose={() => setAddOpen(false)} />}
            {moveEnd && (
                <EndDialog
                    user={moveEnd.username}
                    project={project.name}
                    endsAt={moveEnd.ends_at}
                    max={ownEnd}
                    onSave={(ends) =>
                        memberChange(project.id, addProjectMember(project.id, { user_id: moveEnd.user_id }, moveEnd.role, ends, moveEnd.host_tags), t("common:end.saved", { user: moveEnd.username }))
                    }
                    onClose={() => setMoveEnd(null)}
                />
            )}

            {hostsOf && (
                <HostsDialog
                    userID={hostsOf.user_id}
                    user={hostsOf.username}
                    project={project}
                    hosts={hostsOf.host_tags}
                    onSave={(hosts) =>
                        memberChange(project.id, addProjectMember(project.id, { user_id: hostsOf.user_id }, hostsOf.role, hostsOf.ends_at, hosts), t("common:hostLimit.saved", { user: hostsOf.username }))
                    }
                    onClose={() => setHostsOf(null)}
                />
            )}

            <RemoveMemberDialog
                member={pendingRemove}
                memberCount={members?.length ?? 0}
                project={project}
                onClose={() => setPendingRemove(null)}
                onConfirm={confirmRemove}
            />
            <ConfirmIdentity />
        </>
    );
}

const nameColumn = (t: T): CompleteColumn<ProjectMember> => field("username", t("common:labels.user"), { primary: true });
const roleColumn = (t: T, roles: readonly RoleChoice[] | undefined): CompleteColumn<ProjectMember> => ({
    ...field("role", t("common:labels.role"), { phone: "beside", cell: (m) => <Badge className={cn(WRAP, "max-md:max-w-52")}>{roleName(roles, m.role)}</Badge> }),
    filter: { values: (m) => [m.role], label: (role) => translated("common:roles", role, role) },
});

const hostsColumn = (t: T): CompleteColumn<ProjectMember> =>
    field("host_tags", t("common:hostLimit.column"), { phone: "below", cell: (m) => <HostLimitText hosts={m} />, text: (m) => limitText(t, m) });

const DAY = 86_400_000;
const endColumn = (t: T): CompleteColumn<ProjectMember> =>
    field("ends_at", t("common:end.column"), { phone: "below", cell: (m) => <MemberEnd endsAt={m.ends_at} /> });

function MemberEnd({ endsAt }: { endsAt: string | undefined }) {
    const t = useT();
    const [opened] = useState(Date.now);
    return (
        <span className="inline-flex flex-wrap items-center gap-2">
            <span className="md:hidden">{t("common:end.column")}</span>
            {endsAt ? clockTime(endsAt) : t("common:end.never")}
            {endsAt && Date.parse(endsAt) - opened < 3 * DAY && <Badge tone="warning">{fromNowAhead(endsAt)}</Badge>}
        </span>
    );
}

const memberColumns = (t: T, roles: readonly RoleChoice[] | undefined): readonly CompleteColumn<ProjectMember>[] => [
    nameColumn(t),
    roleColumn(t, roles),
    hostsColumn(t),
    endColumn(t),
];

const managedColumns = (
    t: T,
    projectID: string,
    roles: readonly RoleChoice[] | undefined,
    change: Record<"hosts" | "end" | "remove", (member: ProjectMember) => void>,
): readonly CompleteColumn<ProjectMember>[] => [
    nameColumn(t),
    { ...roleColumn(t, roles), cell: (m) => <MemberRole projectID={projectID} member={m} roles={roles} /> },
    hostsColumn(t),
    endColumn(t),
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (m) => (
            <div className="flex justify-end gap-1 max-md:justify-start">
                <Button variant="ghost" size="sm" onClick={() => change.hosts(m)}>
                    {t("common:hostLimit.change")}
                </Button>
                <Button variant="ghost" size="sm" onClick={() => change.end(m)}>
                    {t("common:end.change")}
                </Button>
                <Button variant="ghost" size="sm" className="text-danger hover:text-danger" onClick={() => change.remove(m)}>
                    <Trash2 />
                    {t("common:actions.remove")}
                </Button>
            </div>
        ),
    },
];

function MemberRole({
    projectID,
    member,
    roles,
}: {
    projectID: string;
    member: ProjectMember;
    roles: readonly RoleChoice[] | undefined;
}) {
    const t = useT();
    const memberChange = useMemberChange();
    const { ask, dialog } = useAccessEnds();
    const change = async (role: string) => {
        try {
            await memberChange(
                projectID,
                // The end and the hosts as shown: if they are no member any more, the
                // change must not add them again with more.
                addProjectMember(projectID, { user_id: member.user_id }, role, member.ends_at, member.host_tags),
                `${member.username} → ${roleName(roles, role)}`,
            );
        } catch (e) {
            toast.error(t("settings:members.roleError", { error: humanizeError(e) }));
        }
    };
    const choose = (role: string) => {
        const next = roles?.find((r) => r.slug === role);
        const lost = { displays: !next?.displays, enrolls: !next?.enrolls };
        return ask(projectID, { id: member.user_id, username: member.username }, t("common:displaysEnd.changeRole"), lost, () => change(role));
    };
    return (
        <>
            <RoleSelect
                held
                size="sm"
                className="min-w-32 max-md:max-w-52 *:data-[slot=select-value]:block *:data-[slot=select-value]:truncate"
                aria-label={t("settings:members.roleOf", { user: member.username })}
                value={member.role}
                roles={roles}
                onChange={(v) => void choose(v)}
            />
            {dialog}
        </>
    );
}

function RemoveMemberDialog({
    member,
    memberCount,
    project,
    onClose,
    onConfirm,
}: {
    member: ProjectMember | null;
    memberCount: number;
    project: { id: string; slug: string };
    onClose: () => void;
    onConfirm: () => Promise<void>;
}) {
    const t = useT();
    const warning = member && memberRemovalWarning({ memberCount, isProjectAdmin: member.role === "admin" });
    return (
        <ConfirmDialog
            open={member !== null}
            onOpenChange={(o) => !o && onClose()}
            title={t("settings:members.remove.title", { user: member?.username ?? "", project: project.slug })}
            description={t("settings:members.remove.description")}
            confirmLabel={t("common:actions.remove")}
            destructive
            onConfirm={onConfirm}
        >
            {warning && (
                <Alert tone="warning" data-testid="member-remove-warning">
                    {warning}
                </Alert>
            )}
            {member && <AccessEnds projectID={project.id} person={{ id: member.user_id, username: member.username }} />}
        </ConfirmDialog>
    );
}

function RoleCounts({ members, roles = [] }: { members: readonly ProjectMember[]; roles?: readonly RoleChoice[] }) {
    const t = useT();
    if (members.length === 0 || roles.length === 0) return null;
    const counts = roles.map((r) => [members.filter((m) => m.role === r.slug).length, roleName(roles, r.slug)] as const);
    return (
        <Badge className={WRAP}>
            {counts
                .filter(([n]) => n > 0)
                .map(([n, role]) => t("settings:members.inRole", { n, role }))
                .join(t("common:comma"))}
        </Badge>
    );
}

function NoMembers({ canAdd }: { canAdd: boolean }) {
    const t = useT();
    return (
        <StateView
            state="empty"
            title={t("settings:members.none")}
            description={
                canAdd
                    ? t("settings:members.noneManage")
                    : t("settings:members.noneAsk")
            }
        />
    );
}
