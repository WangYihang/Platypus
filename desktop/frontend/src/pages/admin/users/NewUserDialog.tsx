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
import { qk } from "@/lib/queryKeys";

import ProjectRow, { NEW_ROW, type ProjectRole } from "./ProjectRow";

const schema = z.object({
    username: z.string().min(1, "username is required"),
    password: z.string().min(8, "Min 8 chars"),
    role: z.string().min(1, "role is required"),
});

// What a global role gives. Operator and viewer give nothing by
// themselves; a custom role says what it adds.
function globalRoleNote(role: string, roles: readonly RoleChoice[] | undefined): string {
    if (role === "admin") return "Sees and controls every project and the server.";
    const only = "Sees only the projects added below; the role in each project decides what they can do there.";
    if (role === "operator" || role === "viewer") return only;
    const description = roles?.find((r) => r.slug === role)?.description;
    return description ? `${description} ${only}` : only;
}

// NewUserDialog creates a user together with their projects. Mount it to
// open it.
export default function NewUserDialog({ roles, onClose }: { roles: readonly RoleChoice[] | undefined; onClose: () => void }) {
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
            throw new Error("Choose a project in every row, or remove the row.");
        }
        await createUser({ ...v, projects: everywhere ? [] : projects });
        toast.success(`Created ${v.username}`);
        void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
        void queryClient.invalidateQueries({ queryKey: ["members"] });
        onClose();
    }

    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title="New user"
                description="The user can change their own password after logging in."
                submitLabel="Create"
                onSubmit={form.handleSubmit(create)}
            >
                <FormRow control={form.control} name="username" label="Username">
                    {(field) => <Input autoFocus {...field} />}
                </FormRow>
                <FormRow control={form.control} name="password" label="Initial password" description="Min 8 characters.">
                    {(field) => <Input type="password" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="role"
                    label="Global role"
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
    const { data: projects = [], error } = useQuery({ queryKey: qk.projects(), queryFn: listProjects });
    const taken = value.map((p) => p.project_id);
    return (
        <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Projects</legend>
            <InlineError error={error} what="Could not load projects" />
            {value.length === 0 && (
                <p className="text-sm text-text-muted">This user will see no project until you add one.</p>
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
                        Remove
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
                Add project
            </Button>
        </fieldset>
    );
}
