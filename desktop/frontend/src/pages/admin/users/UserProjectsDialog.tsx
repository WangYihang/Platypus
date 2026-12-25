import { useState } from "react";
import { toast } from "sonner";
import { useQuery } from "@tanstack/react-query";

import { useAccessEnds } from "@/components/AccessEnds";
import EndDialog from "@/components/EndDialog";
import FormDialog from "@/components/FormDialog";
import HostsDialog from "@/components/HostsDialog";
import InlineError from "@/components/InlineError";
import RoleSelect from "@/components/RoleSelect";
import { Button } from "@/components/ui/button";
import { type UserProject, type UserRow, addProjectMember, listProjects, removeProjectMember } from "@/lib/api";
import { limitText } from "@/lib/hostLimit";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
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
    const [added, setAdded] = useState(0);
    const [moveEnd, setMoveEnd] = useState<UserProject | null>(null);
    const [hostsOf, setHostsOf] = useState<UserProject | null>(null);
    const taken = user.projects.map((p) => p.id);

    async function add() {
        const project = projects.find((p) => p.id === next.project_id)?.name ?? "";
        await memberChange(
            next.project_id,
            addProjectMember(next.project_id, { user_id: user.id }, next.role, next.ends_at, next.host_tags),
            t("admin:users.projects.added", { user: user.username, project }),
        );
        setNext(NEW_ROW);
        setAdded(added + 1);
    }

    // In its place, not in it: a form in a form would send both.
    if (moveEnd) {
        return (
            <EndDialog
                user={user.username}
                project={moveEnd.name}
                endsAt={moveEnd.ends_at}
                onSave={(ends) =>
                    memberChange(moveEnd.id, addProjectMember(moveEnd.id, { user_id: user.id }, moveEnd.role, ends, moveEnd.host_tags), t("common:end.saved", { user: user.username }))
                }
                onClose={() => setMoveEnd(null)}
            />
        );
    }
    if (hostsOf) {
        return (
            <HostsDialog
                userID={user.id}
                user={user.username}
                project={hostsOf}
                hosts={hostsOf.host_tags}
                onSave={(hosts) =>
                    memberChange(hostsOf.id, addProjectMember(hostsOf.id, { user_id: user.id }, hostsOf.role, hostsOf.ends_at, hosts), t("common:hostLimit.saved", { user: user.username }))
                }
                onClose={() => setHostsOf(null)}
            />
        );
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
            submitDisabled={!next.project_id || next.host_tags?.length === 0}
            onSubmit={add}
        >
            <InlineError error={error} what={t("admin:users.projectsFailed")} />
            {user.projects.length === 0 && <p className="text-sm text-text-muted">{t("admin:users.projects.none")}</p>}
            {user.projects.map((p) => (
                <Membership key={p.id} user={user} project={p} onMoveEnd={() => setMoveEnd(p)} onHosts={() => setHostsOf(p)} />
            ))}
            {user.other_projects > 0 && (
                <p className="text-sm text-text-muted">{t("admin:users.projects.hidden", { n: user.other_projects })}</p>
            )}
            {projects.length > taken.length ? (
                <ProjectRow key={added} value={next} onChange={setNext} projects={projects} taken={taken} />
            ) : (
                projects.length > 0 && <p className="text-sm text-text-muted">{t("admin:users.projects.noMore")}</p>
            )}
        </FormDialog>
    );
}

function Membership({ user, project, onMoveEnd, onHosts }: { user: UserRow; project: UserProject; onMoveEnd: () => void; onHosts: () => void }) {
    const t = useT();
    const { data: roles } = useProjectRoles(project.id);
    const memberChange = useMemberChange();
    const [busy, setBusy] = useState(false);
    const { ask, dialog } = useAccessEnds();

    async function save(change: () => Promise<void>, done: string) {
        setBusy(true);
        try {
            await memberChange(project.id, change(), done);
        } catch (e) {
            toast.error(humanizeError(e));
        } finally {
            setBusy(false);
        }
    }

    function changeRole(role: string) {
        const change = () =>
            save(
                () => addProjectMember(project.id, { user_id: user.id }, role, project.ends_at, project.host_tags),
                t("admin:users.projects.roleSaved", { user: user.username, project: project.name }),
            );
        const next = roles?.find((r) => r.slug === role);
        return ask(project.id, user, t("common:displaysEnd.changeRole"), { displays: !next?.displays, enrolls: !next?.enrolls }, change);
    }
    const remove = () =>
        ask(project.id, user, t("common:actions.remove"), { displays: true, enrolls: true }, () =>
            save(() => removeProjectMember(project.id, user.id), t("admin:users.projects.removed", { user: user.username, project: project.name })),
        );

    return (
        <div className={ROW}>
            <span className={`${ROW_PROJECT} grid text-sm`}>
                <span className="truncate">{project.name}</span>
                <Button
                    type="button"
                    variant="link"
                    className="h-auto justify-self-start px-0 text-xs text-text-muted underline"
                    aria-label={t("common:end.title", { user: user.username, project: project.name })}
                    onClick={onMoveEnd}
                >
                    {project.ends_at ? t("common:end.until", { time: clockTime(project.ends_at) ?? "" }) : t("common:end.never")}
                </Button>
                <Button
                    type="button"
                    variant="link"
                    className="h-auto max-w-full justify-self-start px-0 text-left text-xs whitespace-normal text-text-muted underline"
                    aria-label={t("common:hostLimit.title", { user: user.username, project: project.name })}
                    onClick={onHosts}
                >
                    {limitText(t, project)}
                </Button>
            </span>
            <RoleSelect
                held
                aria-label={t("admin:users.projects.roleIn", { project: project.name })}
                className="w-full"
                disabled={busy}
                value={project.role}
                roles={roles}
                onChange={(role) => void changeRole(role)}
            />
            <Button
                type="button"
                variant="ghost"
                className="text-danger hover:text-danger"
                aria-label={t("admin:users.projects.removeFrom", { project: project.name })}
                disabled={busy}
                onClick={() => void remove()}
            >
                {t("common:actions.remove")}
            </Button>
            {dialog}
        </div>
    );
}
