import { useForm } from "react-hook-form";
import { useNavigate } from "react-router-dom";
import { zodResolver } from "@hookform/resolvers/zod";
import { toast } from "sonner";

import FormDialog from "@/components/FormDialog";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { createProject } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import { z } from "@/lib/zod";

import { projectHref } from "./nav";
import { useT } from "@/i18n";

export default function CreateProjectDialog({
    open,
    onOpenChange,
    onCreated,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onCreated: () => void;
}) {
    const t = useT();
    const navigate = useNavigate();
    const projectSchema = z.object({
        name: z.string().min(1, t("layout:createProject.nameRequired")),
        slug: z
            .string()
            .min(1, t("layout:createProject.slugRequired"))
            .regex(/^[a-z0-9][a-z0-9_-]{0,62}$/, {
                message: t("layout:createProject.slugForm"),
            }),
    });
    type FormValues = z.infer<typeof projectSchema>;
    const form = useForm<FormValues>({
        resolver: zodResolver(projectSchema),
        defaultValues: { name: "", slug: "" },
    });

    async function onSubmit(v: FormValues) {
        await createProject(v.name, v.slug);
        toast.success(t("layout:createProject.created", { slug: v.slug }));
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
                title={t("layout:newProject")}
                description={t("layout:createProject.description")}
                submitLabel={t("layout:createProject.submit")}
                onSubmit={() => form.handleSubmit(onSubmit)()}
                stays
            >
                <FormRow
                    control={form.control}
                    name="name"
                    label={t("layout:createProject.name")}
                    description={t("layout:createProject.nameHint")}
                >
                    {(field) => <Input autoFocus maxLength={NAME_MAX} placeholder={t("layout:createProject.nameExample")} {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="slug"
                    label={t("layout:createProject.slug")}
                    description={t("layout:createProject.slugHint")}
                >
                    {/* i18n-ignore: a slug */}
                    {(field) => <Input placeholder="prod" {...field} />}
                </FormRow>
            </FormDialog>
        </Form>
    );
}
