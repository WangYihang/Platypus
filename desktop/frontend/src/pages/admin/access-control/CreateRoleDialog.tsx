import { useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";
import { toast } from "sonner";

import {
    type RBACPermission,
    createRBACRole,
} from "../../../lib/api";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";

import PermissionMatrix from "./PermissionMatrix";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import CheckboxLabel from "@/components/CheckboxLabel";

interface Props {
    open: boolean;
    onOpenChange: (o: boolean) => void;
    permissions: RBACPermission[];
}

export default function CreateRoleDialog({ open, onOpenChange, permissions }: Props) {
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
        toast.success("Role created");
        onOpenChange(false);
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title="New role"
            description="Slugs are stable identifiers stored in users.role and project_members.role. Use lowercase letters and hyphens."
            submitLabel="Create role"
            submitDisabled={!slug.trim() || !name.trim() || (!isGlobal && !isProject)}
            onSubmit={submit}
        >
            <div className="grid grid-cols-2 gap-3">
                <Field label="Slug">
                    <Input value={slug} onChange={(e) => setSlug(e.target.value)} placeholder="oncall" autoFocus />
                </Field>
                <Field label="Name">
                    <Input
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        placeholder="On-call Operator"
                    />
                </Field>
            </div>
            <Field label="Description (optional)">
                <Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
            </Field>
            <div className="flex flex-wrap gap-4">
                <CheckboxLabel checked={isGlobal} onChange={setIsGlobal}>
                    Assignable globally
                </CheckboxLabel>
                <CheckboxLabel checked={isProject} onChange={setIsProject}>
                    Assignable per-project
                </CheckboxLabel>
            </div>
            <PermissionMatrix permissions={permissions} selected={selected} onChange={setSelected} />
        </FormDialog>
    );
}
