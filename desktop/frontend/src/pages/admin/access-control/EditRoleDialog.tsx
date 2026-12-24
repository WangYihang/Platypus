import { useState } from "react";

import { useOnValueChange } from "@/lib/useOnValueChange";
import { toast } from "sonner";

import {
    type RBACPermission,
    type RBACRole,
    updateRBACRole,
} from "../../../lib/api";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";
import { Textarea } from "@/components/ui/textarea";

import PermissionMatrix from "./PermissionMatrix";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import { translated, useT } from "@/i18n";

interface Props {
    role: RBACRole | null;
    onOpenChange: (o: boolean) => void;
    permissions: RBACPermission[];
}

export default function EditRoleDialog({ role, onOpenChange, permissions }: Props) {
    const t = useT();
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
        toast.success(t("admin:access.role.updated"));
        onOpenChange(false);
    }

    return (
        <FormDialog
            open
            onOpenChange={onOpenChange}
            title={t(role.is_builtin ? "admin:access.role.editBuiltin" : "admin:access.role.edit", { role: translated("common:roles", role.slug, role.name) })}
            description={
                role.is_builtin
                    ? t("admin:access.role.editBuiltinNote")
                    : t("admin:access.role.editNote")
            }
            onSubmit={submit}
        >
            <Field label={t("common:labels.name")}>
                <Input value={name} maxLength={NAME_MAX} onChange={(e) => setName(e.target.value)} disabled={role.is_builtin} />
            </Field>
            <Field label={t("common:labels.description")}>
                <Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
            </Field>
            <PermissionMatrix permissions={permissions} selected={selected} onChange={setSelected} />
        </FormDialog>
    );
}
