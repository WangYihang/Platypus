import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient, useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import RoleHelpIcon from "@/components/RoleHelpIcon";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import {
    type ProjectMember,
    addProjectMember,
    listProjectMembers,
    listUsers,
    removeProjectMember,
} from "@/lib/api";
import { useCurrentProject } from "@/layout/ProjectShell";
import { getSessionUser } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useProjectRole } from "@/lib/useProjectRole";
import { useTableState } from "@/lib/useTableState";

import { memberRemovalWarning } from "./memberWarnings";

const ROLES = ["admin", "operator", "viewer"] as const;

const FILTERS = ["role"] as const;
const BY_NAME = { id: "username", desc: false };

const addMemberSchema = z.object({
    user_id: z.string().min(1, "pick a user"),
    role: z.enum(ROLES),
});
type AddMemberValues = z.infer<typeof addMemberSchema>;

// ProjectMembers is who may use the project, and with which role. Global admins can add
// anyone; project-admins can change roles and remove members but not
// add new ones — the backend's /users list is admin-only.
export default function ProjectMembers() {
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const [addOpen, setAddOpen] = useState(false);
    const [pendingRemove, setPendingRemove] = useState<ProjectMember | null>(null);

    const me = getSessionUser();
    const canAdd = me?.role === "admin";
    // Whether the next successful submit closes the dialog.
    // "Add" → true (close); "Add another" → false (keep open and
    // reset form). Tracked as state rather than a closure variable
    // because the value has to live across the async submit.
    const [closeAfterAdd, setCloseAfterAdd] = useState(true);

    const addForm = useForm<AddMemberValues>({
        resolver: zodResolver(addMemberSchema),
        defaultValues: { user_id: "", role: "operator" },
    });

    const {
        data: members,
        error,
        isFetching: loading,
        refetch,
    } = useQuery({
        queryKey: qk.members(project.id),
        queryFn: () => listProjectMembers(project.id),
    });

    function invalidateMembers() {
        return queryClient.invalidateQueries({ queryKey: qk.members(project.id) });
    }

    const usersQuery = useQuery({
        queryKey: qk.adminUsers(),
        queryFn: () => listUsers(),
        enabled: addOpen,
    });

    async function handleAdd(v: AddMemberValues) {
        await addProjectMember(project.id, v.user_id, v.role);
        toast.success("Member added");
        addForm.reset();
        if (closeAfterAdd) setAddOpen(false);
        void invalidateMembers();
    }

    async function confirmRemove() {
        if (!pendingRemove) return;
        await removeProjectMember(project.id, pendingRemove.user_id);
        toast.success(`${pendingRemove.username} removed`);
        void invalidateMembers();
    }

    const existingIds = new Set(members?.map((m) => m.user_id));
    const candidates = (usersQuery.data ?? []).filter((u) => !existingIds.has(u.id));
    // Changing members takes a project admin; global admins count as one.
    const canManage = useProjectRole(project.id) === "admin";
    const columns = useMemo(
        () => (canManage ? managedColumns(project.id, setPendingRemove) : MEMBER_COLUMNS),
        [canManage, project.id],
    );
    const state = useTableState(FILTERS, BY_NAME);

    return (
        <>
            <div className="grid gap-4">
                <Toolbar
                    actions={
                        canAdd && (
                            <Button size="sm" onClick={() => setAddOpen(true)}>
                                <Plus />
                                Add member
                            </Button>
                        )
                    }
                >
                    {members && <RoleCounts members={members} />}
                </Toolbar>
                {members && !canAdd && <MembersNote canManage={canManage} />}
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
                    toolbar={<RoleHelpIcon />}
                    empty={<NoMembers canAdd={canAdd} />}
                />
            </div>

            <Form {...addForm}>
                <FormDialog
                    open={addOpen}
                    onOpenChange={(o) => {
                        setAddOpen(o);
                        if (!o) addForm.reset();
                    }}
                    title="Add project member"
                    description="Grant a global user access to this project."
                    submitLabel="Add"
                    onSubmit={addForm.handleSubmit(handleAdd)}
                    extraActions={
                        <Button
                            type="submit"
                            variant="outline"
                            onClick={() => setCloseAfterAdd(false)}
                            title="Add this member and keep the dialog open"
                        >
                            Add another
                        </Button>
                    }
                >
                    <InlineError error={usersQuery.error} what="Could not load users" />
                    <FormRow control={addForm.control} name="user_id" label="User">
                        {(field) => (
                            <OptionSelect
                                placeholder="Select a user"
                                options={candidates.map((u) => ({
                                    value: u.id,
                                    label: `${u.username} (${u.role})`,
                                }))}
                                {...field}
                            />
                        )}
                    </FormRow>
                    <FormRow control={addForm.control} name="role" label="Project role">
                        {(field) => <OptionSelect options={ROLES} {...field} />}
                    </FormRow>
                </FormDialog>
            </Form>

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

const MEMBER_COLUMNS: readonly CompleteColumn<ProjectMember>[] = [
    field("username", "User", { primary: true }),
    field("role", "Role", { filter: true, phone: "beside", cell: (m) => <Badge>{m.role}</Badge> }),
];

const managedColumns = (
    projectID: string,
    remove: (member: ProjectMember) => void,
): readonly CompleteColumn<ProjectMember>[] => [
    MEMBER_COLUMNS[0],
    { ...MEMBER_COLUMNS[1], cell: (m) => <MemberRole projectID={projectID} member={m} /> },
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

function MemberRole({ projectID, member }: { projectID: string; member: ProjectMember }) {
    const queryClient = useQueryClient();
    const change = async (role: ProjectMember["role"]) => {
        try {
            await addProjectMember(projectID, member.user_id, role);
            toast.success(`${member.username} → ${role}`);
            void queryClient.invalidateQueries({ queryKey: qk.members(projectID) });
        } catch (e) {
            toast.error(`role: ${humanizeError(e)}`);
        }
    };
    return (
        <OptionSelect
            size="sm"
            className="min-w-32"
            aria-label={`Role of ${member.username}`}
            value={member.role}
            options={ROLES}
            onChange={(v) => void change(v as ProjectMember["role"])}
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

function RoleCounts({ members }: { members: readonly ProjectMember[] }) {
    if (members.length === 0) return null;
    const counts = ROLES.map((r) => [members.filter((m) => m.role === r).length, r] as const);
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

function MembersNote({ canManage }: { canManage: boolean }) {
    return (
        <Alert>
            {canManage
                ? "Adding new members requires global admin. Ask one to add the user, then you can adjust their project role from this table."
                : "You need the admin role in this project to change its members."}
        </Alert>
    );
}
