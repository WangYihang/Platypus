import { useState } from "react";
import { Plus } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import Choices from "@/components/Choices";
import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import RoleSelect from "@/components/RoleSelect";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { type RoleChoice, createUser, inviteUser, listProjects } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import { longEnough, passwordRefused, tooShort, useShortestPassword } from "@/lib/newPassword";
import { qk } from "@/lib/queryKeys";
import { roleDescription } from "@/lib/roleDescription";

import type { MadeLink } from "./LinkDialog";
import ProjectRow, { NEW_ROW, type ProjectRole } from "./ProjectRow";
import { t, useT } from "@/i18n";

const role = z.string().min(1, { error: () => t("admin:users.new.roleRequired") });
// The fields that the way in does not need are not looked at.
const schemas = (shortest: number) => ({
    link: z.object({
        recipient: z.string().trim().min(1, { error: () => t("admin:links.recipientRequired") }),
        username: z.string(),
        password: z.string(),
        role,
    }),
    password: z.object({
        recipient: z.string(),
        username: z.string().min(1, { error: () => t("admin:users.new.usernameRequired") }),
        password: z.string().refine((v) => longEnough(v, shortest), { error: () => tooShort(shortest) }),
        role,
    }),
});
type Schemas = ReturnType<typeof schemas>;
type Values = z.infer<Schemas["link"]>;
type How = keyof Schemas;

// What a global role gives. Operator and viewer give nothing by
// themselves; a custom role says what it adds.
function globalRoleNote(role: string, roles: readonly RoleChoice[] | undefined): string {
    if (role === "admin") return t("admin:users.new.adminNote");
    const only = t("admin:users.new.onlyNote");
    if (role === "operator" || role === "viewer") return only;
    const description = roleDescription(roles?.find((r) => r.slug === role));
    return description ? `${description} ${only}` : only;
}

interface Props {
    roles: readonly RoleChoice[] | undefined;
    onClose: () => void;
    onLink: (link: MadeLink) => void;
}

// NewUserDialog invites somebody with a link, or creates a user, together with
// their projects. Mount it to open it.
export default function NewUserDialog({ roles, onClose, onLink }: Props) {
    const t = useT();
    const queryClient = useQueryClient();
    const [how, setHow] = useState<How>("link");
    const [projects, setProjects] = useState<ProjectRole[]>([]);
    const shortest = useShortestPassword();
    const form = useForm<Values>({
        resolver: zodResolver(schemas(shortest)[how]),
        defaultValues: { recipient: "", username: "", password: "", role: "viewer" },
    });
    const role = useWatch({ control: form.control, name: "role" });
    const byLink = how === "link";
    const everywhere = role === "admin";

    function change(next: How) {
        setHow(next);
        form.clearErrors();
        // An invitation makes no administrator.
        if (next === "link" && everywhere) form.setValue("role", "viewer");
    }

    async function create({ recipient, username, password, role }: Values) {
        if (!everywhere && projects.some((p) => !p.project_id)) {
            throw new Error(t("admin:users.new.emptyRow"));
        }
        if (!everywhere && projects.some((p) => p.host_tags?.length === 0)) {
            throw new Error(t("common:hostLimit.required"));
        }
        if (byLink) {
            const link = await inviteUser({ recipient, role, projects });
            void queryClient.invalidateQueries({ queryKey: qk.accountLinks() });
            onLink({ ...link, kind: "invitation", recipient });
        } else {
            try {
                await createUser({ username, password, role, projects: everywhere ? [] : projects });
            } catch (e) {
                const refused = passwordRefused(e);
                if (!refused) throw e;
                form.setError("password", { message: refused });
                return;
            }
            toast.success(t("admin:users.new.created", { user: username }));
            void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
            void queryClient.invalidateQueries({ queryKey: ["members"] });
        }
        onClose();
    }

    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title={t("admin:users.new.title")}
                description={t(byLink ? "admin:links.description" : "admin:users.new.description")}
                submitLabel={t(byLink ? "admin:links.create" : "common:actions.create")}
                onSubmit={() => form.handleSubmit(create)()}
                stays
            >
                <Choices
                    label={t("admin:links.how")}
                    value={how}
                    onChange={change}
                    options={[
                        { value: "link", label: t("admin:links.invite") },
                        { value: "password", label: t("admin:links.typePassword") },
                    ]}
                />
                {byLink ? (
                    <FormRow control={form.control} name="recipient" label={t("admin:links.recipient")} description={t("admin:links.recipientHint")}>
                        {(field) => <Input autoFocus maxLength={NAME_MAX} {...field} />}
                    </FormRow>
                ) : (
                    <>
                        <FormRow control={form.control} name="username" label={t("common:labels.username")}>
                            {(field) => <Input autoFocus maxLength={NAME_MAX} {...field} />}
                        </FormRow>
                        <FormRow control={form.control} name="password" label={t("admin:users.new.password")} description={t("common:password.hint", { count: shortest })}>
                            {(field) => <Input type="password" {...field} />}
                        </FormRow>
                    </>
                )}
                <FormRow
                    control={form.control}
                    name="role"
                    label={t("admin:users.globalRole")}
                    description={
                        <>
                            {globalRoleNote(role, roles)}
                            {byLink && <span className="block">{t("admin:links.noAdministrator")}</span>}
                        </>
                    }
                >
                    {(field) => <RoleSelect roles={byLink ? roles?.filter((r) => r.slug !== "admin") : roles} {...field} />}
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
