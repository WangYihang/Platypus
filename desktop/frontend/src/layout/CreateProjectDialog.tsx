import { useForm } from "react-hook-form";
import { useNavigate } from "react-router-dom";
import { zodResolver } from "@hookform/resolvers/zod";
import { toast } from "sonner";

import FormDialog from "@/components/FormDialog";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { createProject } from "@/lib/api";
import { z } from "@/lib/zod";

import { projectHref } from "./nav";

export default function CreateProjectDialog({
    open,
    onOpenChange,
    onCreated,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onCreated: () => void;
}) {
    const navigate = useNavigate();
    const projectSchema = z.object({
        name: z.string().min(1, "project name is required"),
        slug: z
            .string()
            .min(1, "slug is required")
            .regex(/^[a-z0-9][a-z0-9_-]{0,62}$/, {
                message: "a-z, 0-9, _ and - only; must start alphanumeric",
            }),
    });
    type FormValues = z.infer<typeof projectSchema>;
    const form = useForm<FormValues>({
        resolver: zodResolver(projectSchema),
        defaultValues: { name: "", slug: "" },
    });

    async function onSubmit(v: FormValues) {
        await createProject(v.name, v.slug);
        toast.success(`Created project ${v.slug}`);
        onOpenChange(false);
        form.reset();
        onCreated();
        // Land inside the new project on Hosts — Overview at zero
        // hosts is uninformative; Hosts is the canonical "now
        // enrol your first agent" surface.
        void navigate(projectHref(v.slug, "hosts"));
    }

    return (
        <Form {...form}>
            <FormDialog
                open={open}
                onOpenChange={(o) => {
                    onOpenChange(o);
                    if (!o) form.reset();
                }}
                title="New project"
                description="Projects scope every resource (hosts, sessions, tokens)."
                submitLabel="Create"
                onSubmit={form.handleSubmit(onSubmit)}
            >
                <FormRow
                    control={form.control}
                    name="name"
                    label="Project name"
                    description="Human-friendly — shown in the top bar."
                >
                    {(field) => <Input autoFocus placeholder="Production" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="slug"
                    label="Slug"
                    description="URL-safe id, unique across projects."
                >
                    {(field) => <Input placeholder="prod" {...field} />}
                </FormRow>
            </FormDialog>
        </Form>
    );
}
