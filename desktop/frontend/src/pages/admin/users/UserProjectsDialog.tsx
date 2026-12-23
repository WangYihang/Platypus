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
import { useT } from "@/i18n";

// UserProjectsDialog shows and changes the projects a user is a member of.
// Each change is saved at once, as on a project's Members page.
export default function UserProjectsDialog({ user, onClose }: { user: UserRow; onClose: () => void }) {
    const t = useT();
    const { data: projects = [], error } = useQuery({ queryKey: qk.projects(), queryFn: listProjects });
    const memberChange = useMemberChange();
    const [next, setNext] = useState(NEW_ROW);
    const taken = user.projects.map((p) => p.id);

    async function add() {
        const project = projects.find((p) => p.id === next.project_id)?.name ?? "";
        await memberChange(
            next.project_id,
            addProjectMember(next.project_id, { user_id: user.id }, next.role),
            t("admin:users.projects.added", { user: user.username, project }),
        );
        setNext(NEW_ROW);
    }

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={t("admin:users.projects.title", { user: user.username })}
            description={
                user.role === "admin"
                    ? t("admin:users.projects.adminNote")
                    : t("admin:users.projects.note")
            }
            submitLabel={t("common:actions.add")}
            cancelLabel={t("common:actions.close")}
            submitDisabled={!next.project_id}
            onSubmit={add}
        >
            <InlineError error={error} what={t("admin:users.projectsFailed")} />
            {user.projects.length === 0 && <p className="text-sm text-text-muted">{t("admin:users.projects.none")}</p>}
            {user.projects.map((p) => (
                <Membership key={p.id} user={user} project={p} />
            ))}
            {user.other_projects > 0 && (
                <p className="text-sm text-text-muted">{t("admin:users.projects.hidden", { n: user.other_projects })}</p>
            )}
            {projects.length > taken.length ? (
                <ProjectRow value={next} onChange={setNext} projects={projects} taken={taken} />
            ) : (
                projects.length > 0 && <p className="text-sm text-text-muted">{t("admin:users.projects.noMore")}</p>
            )}
        </FormDialog>
    );
}

function Membership({ user, project }: { user: UserRow; project: UserProject }) {
    const t = useT();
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
                aria-label={t("admin:users.projects.roleIn", { project: project.name })}
                className="w-full"
                disabled={busy}
                value={project.role}
                roles={roles}
                onChange={(role) =>
                    void save(
                        addProjectMember(project.id, { user_id: user.id }, role),
                        t("admin:users.projects.roleSaved", { user: user.username, project: project.name }),
                    )
                }
            />
            <Button
                type="button"
                variant="ghost"
                className="text-danger hover:text-danger"
                aria-label={t("admin:users.projects.removeFrom", { project: project.name })}
                disabled={busy}
                onClick={() =>
                    void save(removeProjectMember(project.id, user.id), t("admin:users.projects.removed", { user: user.username, project: project.name }))
                }
            >
                {t("common:actions.remove")}
            </Button>
        </div>
    );
}
