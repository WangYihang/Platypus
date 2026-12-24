import { useState } from "react";
import { Plus } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import RoleSelect from "@/components/RoleSelect";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { type RoleChoice, createUser, listProjects } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import { qk } from "@/lib/queryKeys";

import ProjectRow, { NEW_ROW, type ProjectRole } from "./ProjectRow";
import { t, useT } from "@/i18n";

const schema = z.object({
    username: z.string().min(1, { error: () => t("admin:users.new.usernameRequired") }),
    password: z.string().min(8, { error: () => t("common:password.min") }),
    role: z.string().min(1, { error: () => t("admin:users.new.roleRequired") }),
});

// What a global role gives. Operator and viewer give nothing by
// themselves; a custom role says what it adds.
function globalRoleNote(role: string, roles: readonly RoleChoice[] | undefined): string {
    if (role === "admin") return t("admin:users.new.adminNote");
    const only = t("admin:users.new.onlyNote");
    if (role === "operator" || role === "viewer") return only;
    const description = roles?.find((r) => r.slug === role)?.description;
    return description ? `${description} ${only}` : only;
}

// NewUserDialog creates a user together with their projects. Mount it to
// open it.
export default function NewUserDialog({ roles, onClose }: { roles: readonly RoleChoice[] | undefined; onClose: () => void }) {
    const t = useT();
    const queryClient = useQueryClient();
    const [projects, setProjects] = useState<ProjectRole[]>([]);
    const form = useForm<z.infer<typeof schema>>({
        resolver: zodResolver(schema),
        defaultValues: { username: "", password: "", role: "viewer" },
    });
    const role = useWatch({ control: form.control, name: "role" });
    const everywhere = role === "admin";

    async function create(v: z.infer<typeof schema>) {
        if (!everywhere && projects.some((p) => !p.project_id)) {
            throw new Error(t("admin:users.new.emptyRow"));
        }
        await createUser({ ...v, projects: everywhere ? [] : projects });
        toast.success(t("admin:users.new.created", { user: v.username }));
        void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
        void queryClient.invalidateQueries({ queryKey: ["members"] });
        onClose();
    }

    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title={t("admin:users.new.title")}
                description={t("admin:users.new.description")}
                submitLabel={t("common:actions.create")}
                onSubmit={form.handleSubmit(create)}
            >
                <FormRow control={form.control} name="username" label={t("common:labels.username")}>
                    {(field) => <Input autoFocus maxLength={NAME_MAX} {...field} />}
                </FormRow>
                <FormRow control={form.control} name="password" label={t("admin:users.new.password")} description={t("common:password.hint")}>
                    {(field) => <Input type="password" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="role"
                    label={t("admin:users.globalRole")}
                    description={globalRoleNote(role, roles)}
                >
                    {(field) => <RoleSelect roles={roles} {...field} />}
                </FormRow>
                {!everywhere && <Projects value={projects} onChange={setProjects} />}
            </FormDialog>
        </Form>
    );
}

function Projects({ value, onChange }: { value: ProjectRole[]; onChange: (value: ProjectRole[]) => void }) {
    const t = useT();
    const { data: projects = [], error } = useQuery({ queryKey: qk.projects(), queryFn: listProjects });
    const taken = value.map((p) => p.project_id);
    return (
        <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">{t("layout:nav.projects")}</legend>
            <InlineError error={error} what={t("admin:users.projectsFailed")} />
            {value.length === 0 && (
                <p className="text-sm text-text-muted">{t("admin:users.new.noProject")}</p>
            )}
            {value.map((row, i) => (
                <ProjectRow
                    key={i}
                    value={row}
                    onChange={(next) => onChange(value.with(i, next))}
                    projects={projects}
                    taken={taken}
                >
                    <Button type="button" variant="ghost" onClick={() => onChange(value.toSpliced(i, 1))}>
                        {t("common:actions.remove")}
                    </Button>
                </ProjectRow>
            ))}
            <Button
                type="button"
                variant="outline"
                size="sm"
                className="justify-self-start"
                disabled={value.length >= projects.length}
                onClick={() => onChange([...value, NEW_ROW])}
            >
                <Plus />
                {t("admin:users.new.addProject")}
            </Button>
        </fieldset>
    );
}
