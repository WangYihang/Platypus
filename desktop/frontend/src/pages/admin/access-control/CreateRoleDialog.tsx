import { useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";
import { toast } from "sonner";

import {
    type RBACPermission,
    createRBACRole,
} from "../../../lib/api";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";
import { Textarea } from "@/components/ui/textarea";

import PermissionMatrix from "./PermissionMatrix";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import CheckboxLabel from "@/components/CheckboxLabel";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    onOpenChange: (o: boolean) => void;
    permissions: RBACPermission[];
}

export default function CreateRoleDialog({ open, onOpenChange, permissions }: Props) {
    const t = useT();
    const [slug, setSlug] = useState("");
    const [name, setName] = useState("");
    const [description, setDescription] = useState("");
    const [isGlobal, setIsGlobal] = useState(true);
    const [isProject, setIsProject] = useState(true);
    const [selected, setSelected] = useState<Set<string>>(new Set());

    useResetOnOpen(open, () => {
        setSlug("");
        setName("");
        setDescription("");
        setIsGlobal(true);
        setIsProject(true);
        setSelected(new Set());
    });

    async function submit() {
        await createRBACRole({
            slug: slug.trim(),
            name: name.trim(),
            description: description.trim() || undefined,
            is_global: isGlobal,
            is_project: isProject,
            permissions: Array.from(selected),
        });
        toast.success(t("admin:access.role.created"));
        onOpenChange(false);
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("admin:access.role.new")}
            description={t("admin:access.role.newNote")}
            submitLabel={t("admin:access.role.create")}
            submitDisabled={!slug.trim() || !name.trim() || (!isGlobal && !isProject)}
            onSubmit={submit}
        >
            <div className="grid grid-cols-2 gap-3">
                <Field label={t("common:labels.slug")}>
                    <Input value={slug} maxLength={NAME_MAX} onChange={(e) => setSlug(e.target.value)} placeholder="oncall" /* i18n-ignore: an example of a slug */ autoFocus />
                </Field>
                <Field label={t("common:labels.name")}>
                    <Input
                        value={name}
                        maxLength={NAME_MAX}
                        onChange={(e) => setName(e.target.value)}
                        placeholder={t("admin:access.role.example")}
                    />
                </Field>
            </div>
            <Field label={t("common:labels.descriptionOptional")}>
                <Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
            </Field>
            <div className="flex flex-wrap gap-4">
                <CheckboxLabel checked={isGlobal} onChange={setIsGlobal}>
                    {t("admin:access.role.global")}
                </CheckboxLabel>
                <CheckboxLabel checked={isProject} onChange={setIsProject}>
                    {t("admin:access.role.project")}
                </CheckboxLabel>
            </div>
            <PermissionMatrix permissions={permissions} selected={selected} onChange={setSelected} />
        </FormDialog>
    );
}
