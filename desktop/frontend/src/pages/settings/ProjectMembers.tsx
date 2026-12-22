import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQuery } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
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
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { roleName, useMemberChange, useProjectRoles } from "@/lib/useRoles";
import { useTableState } from "@/lib/useTableState";

import AddMemberDialog from "./AddMemberDialog";
import { memberRemovalWarning } from "./memberWarnings";

const FILTERS = ["role"] as const;
const BY_NAME = { id: "username", desc: false };

// ProjectMembers is who may use the project, and with which role. Whoever
// may change the project's settings adds, changes and removes members.
export default function ProjectMembers() {
    const project = useCurrentProject();
    const memberChange = useMemberChange();
    const { data: roles } = useProjectRoles(project.id);
    const [addOpen, setAddOpen] = useState(false);
    const [pendingRemove, setPendingRemove] = useState<ProjectMember | null>(null);

    const {
        data: members,
        error,
        isFetching: loading,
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
            `${pendingRemove.username} removed`,
        );
    }

    const access = useAccess(project.id);
    const canManage = access.can("projects:settings");
    const columns = useMemo(
        () => (canManage ? managedColumns(project.id, roles, setPendingRemove) : memberColumns(roles)),
        [canManage, project.id, roles],
    );
    const state = useTableState(FILTERS, BY_NAME);

    return (
        <>
            <div className="grid gap-4">
                <Toolbar
                    actions={
                        canManage && (
                            <Button size="sm" onClick={() => setAddOpen(true)}>
                                <Plus />
                                Add member
                            </Button>
                        )
                    }
                >
                    {members && <RoleCounts members={members} roles={roles} />}
                </Toolbar>
                {members && access.known && !canManage && <Alert>{access.need("projects:settings")}.</Alert>}
                <DataTable<ProjectMember>
                    mode="complete"
                    id="members"
                    noun="member"
                    state={state}
                    columns={columns}
                    rows={members}
                    error={error}
                    refetch={refetch}
                    refreshing={loading}
                    refreshable
                    rowID={(m) => m.user_id}
                    search="Search members"
                    toolbar={<RoleHelpIcon roles={roles} />}
                    empty={<NoMembers canAdd={canManage} />}
                />
            </div>

            {addOpen && <AddMemberDialog project={project} members={members} roles={roles} onClose={() => setAddOpen(false)} />}

            <RemoveMemberDialog
                member={pendingRemove}
                memberCount={members?.length ?? 0}
                projectSlug={project.slug}
                onClose={() => setPendingRemove(null)}
                onConfirm={confirmRemove}
            />
        </>
    );
}

const NAME_COLUMN: CompleteColumn<ProjectMember> = field("username", "User", { primary: true });
const roleColumn = (roles: readonly RoleChoice[] | undefined): CompleteColumn<ProjectMember> =>
    field("role", "Role", { filter: true, phone: "beside", cell: (m) => <Badge>{roleName(roles, m.role)}</Badge> });

const memberColumns = (roles: readonly RoleChoice[] | undefined): readonly CompleteColumn<ProjectMember>[] => [
    NAME_COLUMN,
    roleColumn(roles),
];

const managedColumns = (
    projectID: string,
    roles: readonly RoleChoice[] | undefined,
    remove: (member: ProjectMember) => void,
): readonly CompleteColumn<ProjectMember>[] => [
    NAME_COLUMN,
    { ...roleColumn(roles), cell: (m) => <MemberRole projectID={projectID} member={m} roles={roles} /> },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "below",
        cell: (m) => (
            <Button variant="ghost" size="sm" className="text-danger hover:text-danger" onClick={() => remove(m)}>
                <Trash2 />
                Remove
            </Button>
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
    const memberChange = useMemberChange();
    const change = async (role: string) => {
        try {
            await memberChange(
                projectID,
                addProjectMember(projectID, { user_id: member.user_id }, role),
                `${member.username} → ${roleName(roles, role)}`,
            );
        } catch (e) {
            toast.error(`role: ${humanizeError(e)}`);
        }
    };
    return (
        <RoleSelect
            held
            size="sm"
            className="min-w-32"
            aria-label={`Role of ${member.username}`}
            value={member.role}
            roles={roles}
            onChange={(v) => void change(v)}
        />
    );
}

function RemoveMemberDialog({
    member,
    memberCount,
    projectSlug,
    onClose,
    onConfirm,
}: {
    member: ProjectMember | null;
    memberCount: number;
    projectSlug: string;
    onClose: () => void;
    onConfirm: () => Promise<void>;
}) {
    const warning = member && memberRemovalWarning({ memberCount, isProjectAdmin: member.role === "admin" });
    return (
        <ConfirmDialog
            open={member !== null}
            onOpenChange={(o) => !o && onClose()}
            title={`Remove ${member?.username} from ${projectSlug}?`}
            description="They lose access to this project. Other projects and their global account are untouched."
            confirmLabel="Remove"
            destructive
            onConfirm={onConfirm}
        >
            {warning && (
                <Alert tone="warning" data-testid="member-remove-warning">
                    {warning}
                </Alert>
            )}
        </ConfirmDialog>
    );
}

function RoleCounts({ members, roles = [] }: { members: readonly ProjectMember[]; roles?: readonly RoleChoice[] }) {
    if (members.length === 0 || roles.length === 0) return null;
    const counts = roles.map((r) => [members.filter((m) => m.role === r.slug).length, r.name] as const);
    return (
        <Badge>
            {counts
                .filter(([n]) => n > 0)
                .map(([n, r]) => `${n} ${r}`)
                .join(", ")}
        </Badge>
    );
}

function NoMembers({ canAdd }: { canAdd: boolean }) {
    return (
        <StateView
            state="empty"
            title="No members"
            description={
                canAdd
                    ? "Members give Operator or Viewer access to this project. Global admins (you included) can already see every project — they don't need to be members."
                    : "No members on this project yet. Global admins still have access; ask one to add a user if other operators or viewers need it."
            }
        />
    );
}
