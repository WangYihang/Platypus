import type { ReactNode } from "react";

import EndField from "@/components/EndField";
import HostsField from "@/components/HostsField";
import OptionSelect from "@/components/OptionSelect";
import RoleSelect from "@/components/RoleSelect";
import type { Project } from "@/lib/api";
import { roleDescription } from "@/lib/roleDescription";
import { useProjectRoles } from "@/lib/useRoles";
import { useT } from "@/i18n";

export interface ProjectRole {
    project_id: string;
    role: string;
    ends_at?: string;
    /** The tags of the hosts they see; undefined for every host. */
    host_tags?: string[];
}

export const NEW_ROW: ProjectRole = { project_id: "", role: "viewer" };

// The project, the role in it and a button; on a phone the project has a
// line of its own.
export const ROW = "grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 sm:grid-cols-[minmax(0,1fr)_11rem_6rem]";
export const ROW_PROJECT = "col-span-2 min-w-0 sm:col-span-1";

// ProjectRow chooses a project, among those not taken, and the role in it.
export default function ProjectRow({
    value,
    onChange,
    projects,
    taken,
    children,
}: {
    value: ProjectRole;
    onChange: (value: ProjectRole) => void;
    projects: readonly Project[];
    taken: readonly string[];
    children?: ReactNode;
}) {
    const t = useT();
    const { data: roles } = useProjectRoles(value.project_id);
    const role = roles?.find((r) => r.slug === value.role);
    return (
        <div className="grid gap-1">
            <div className={ROW}>
                <div className={ROW_PROJECT}>
                    <OptionSelect
                        aria-label={t("admin:users.row.project")}
                        className="w-full"
                        placeholder={t("admin:users.row.selectProject")}
                        value={value.project_id}
                        options={projects
                            .filter((p) => p.id === value.project_id || !taken.includes(p.id))
                            .map((p) => ({ value: p.id, label: p.name }))}
                        onChange={(project_id) => onChange({ ...value, project_id, host_tags: undefined })}
                    />
                </div>
                <RoleSelect
                    aria-label={t("admin:users.row.role")}
                    className="w-full"
                    placeholder={t("admin:users.row.selectRole")}
                    disabled={!roles}
                    value={value.role}
                    roles={roles}
                    onChange={(r) => onChange({ ...value, role: r })}
                />
                {children}
            </div>
            {role?.description && <p className="text-xs text-text-muted">{roleDescription(role)}</p>}
            <div className="flex flex-wrap items-center gap-2 text-sm">
                {t("common:end.label")}
                <EndField value={value.ends_at} onChange={(ends_at) => onChange({ ...value, ends_at })} />
            </div>
            {value.project_id && (
                <HostsField key={value.project_id} projectID={value.project_id} value={value.host_tags} onChange={(host_tags) => onChange({ ...value, host_tags })} />
            )}
        </div>
    );
}
