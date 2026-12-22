import { useState } from "react";
import { toast } from "sonner";
import { useQuery } from "@tanstack/react-query";

import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import RoleSelect from "@/components/RoleSelect";
import { Button } from "@/components/ui/button";
import { type UserProject, type UserRow, addProjectMember, listProjects, removeProjectMember } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useMemberChange, useProjectRoles } from "@/lib/useRoles";

import ProjectRow, { NEW_ROW, ROW, ROW_PROJECT } from "./ProjectRow";

// UserProjectsDialog shows and changes the projects a user is a member of.
// Each change is saved at once, as on a project's Members page.
export default function UserProjectsDialog({ user, onClose }: { user: UserRow; onClose: () => void }) {
    const { data: projects = [], error } = useQuery({ queryKey: qk.projects(), queryFn: listProjects });
    const memberChange = useMemberChange();
    const [next, setNext] = useState(NEW_ROW);
    const taken = user.projects.map((p) => p.id);

    async function add() {
        const name = projects.find((p) => p.id === next.project_id)?.name;
        await memberChange(
            next.project_id,
            addProjectMember(next.project_id, { user_id: user.id }, next.role),
            `Added ${user.username} to ${name}`,
        );
        setNext(NEW_ROW);
    }

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={`Projects of ${user.username}`}
            description={
                user.role === "admin"
                    ? "Sees every project as a global admin. The roles below count only without that role."
                    : "Changes are saved at once."
            }
            submitLabel="Add"
            cancelLabel="Close"
            submitDisabled={!next.project_id}
            onSubmit={add}
        >
            <InlineError error={error} what="Could not load projects" />
            {user.projects.length === 0 && <p className="text-sm text-text-muted">No project yet.</p>}
            {user.projects.map((p) => (
                <Membership key={p.id} user={user} project={p} />
            ))}
            {user.other_projects > 0 && (
                <p className="text-sm text-text-muted">And {user.other_projects} you cannot see.</p>
            )}
            {projects.length > taken.length ? (
                <ProjectRow value={next} onChange={setNext} projects={projects} taken={taken} />
            ) : (
                projects.length > 0 && <p className="text-sm text-text-muted">No other project to add.</p>
            )}
        </FormDialog>
    );
}

function Membership({ user, project }: { user: UserRow; project: UserProject }) {
    const { data: roles } = useProjectRoles(project.id);
    const memberChange = useMemberChange();
    const [busy, setBusy] = useState(false);

    async function save(change: Promise<void>, done: string) {
        setBusy(true);
        try {
            await memberChange(project.id, change, done);
        } catch (e) {
            toast.error(humanizeError(e));
        } finally {
            setBusy(false);
        }
    }

    return (
        <div className={ROW}>
            <span className={`${ROW_PROJECT} truncate text-sm`}>{project.name}</span>
            <RoleSelect
                held
                aria-label={`Role in ${project.name}`}
                className="w-full"
                disabled={busy}
                value={project.role}
                roles={roles}
                onChange={(role) =>
                    void save(
                        addProjectMember(project.id, { user_id: user.id }, role),
                        `Saved ${user.username}'s role in ${project.name}`,
                    )
                }
            />
            <Button
                type="button"
                variant="ghost"
                className="text-danger hover:text-danger"
                aria-label={`Remove from ${project.name}`}
                disabled={busy}
                onClick={() =>
                    void save(removeProjectMember(project.id, user.id), `Removed ${user.username} from ${project.name}`)
                }
            >
                Remove
            </Button>
        </div>
    );
}
