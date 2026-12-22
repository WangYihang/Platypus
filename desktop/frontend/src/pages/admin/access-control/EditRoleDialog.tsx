import { useState } from "react";

import { useOnValueChange } from "@/lib/useOnValueChange";
import { toast } from "sonner";

import {
    type RBACPermission,
    type RBACRole,
    updateRBACRole,
} from "../../../lib/api";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";

import PermissionMatrix from "./PermissionMatrix";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";

interface Props {
    role: RBACRole | null;
    onOpenChange: (o: boolean) => void;
    permissions: RBACPermission[];
}

export default function EditRoleDialog({ role, onOpenChange, permissions }: Props) {
    const [name, setName] = useState("");
    const [description, setDescription] = useState("");
    const [selected, setSelected] = useState<Set<string>>(new Set());

    // Keyed on the role rather than on `open`: this dialog is reused
    // for whichever role the operator picked, and the fields have to
    // follow that, not the open flag.
    useOnValueChange(role, (next) => {
        if (!next) return;
        setName(next.name);
        setDescription(next.description ?? "");
        setSelected(new Set(next.permissions));
    });

    if (!role) return null;

    async function submit() {
        if (!role) return;
        await updateRBACRole(role.slug, {
            name: role.is_builtin ? undefined : name,
            description,
            permissions: Array.from(selected),
        });
        toast.success("Role updated");
        onOpenChange(false);
    }

    return (
        <FormDialog
            open
            onOpenChange={onOpenChange}
            title={`${role.is_builtin ? "Edit builtin role" : "Edit role"}: ${role.name}`}
            description={
                role.is_builtin
                    ? "Builtin role names and slot affinity are locked. The permission set can still be tuned."
                    : "Name and permission set are editable."
            }
            onSubmit={submit}
        >
            <Field label="Name">
                <Input value={name} onChange={(e) => setName(e.target.value)} disabled={role.is_builtin} />
            </Field>
            <Field label="Description">
                <Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
            </Field>
            <PermissionMatrix permissions={permissions} selected={selected} onChange={setSelected} />
        </FormDialog>
    );
}
