import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import StateView from "@/components/StateView";
import { Input } from "@/components/ui/input";
import { translated, useT } from "@/i18n";
import { changeRole, createRole, getRoleDocument } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import { qk } from "@/lib/queryKeys";
import AccessEditor from "@/pages/access/AccessEditor";
import { type AccessDocument, NEW_ROLE, writeDocument } from "@/pages/access/document";
import { SAVED } from "@/pages/access/LeaveGuard";
import { type AccessData, useAccessData } from "@/pages/access/useAccessData";

import { ROLES_PATH } from "./paths";

// RolePage makes a role, or changes the one in the address.
export default function RolePage() {
    const { slug } = useParams();
    const { data, error, retry } = useAccessData("role");
    if (!data) return <StateView state="loading" error={error} onRetry={retry} />;
    return slug ? <ChangeRole key={slug} slug={slug} data={data} /> : <NewRole data={data} />;
}

function useCommon(data: AccessData, saved: string) {
    const t = useT();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    return {
        common: {
            kind: "role" as const,
            data,
            back: { to: ROLES_PATH, label: t("layout:nav.accessControl") },
            guide: "roleJSON" as const,
        },
        done: () => {
            toast.success(saved);
            void queryClient.invalidateQueries({ queryKey: qk.adminRoles() });
            // It may be the user's own role.
            void queryClient.invalidateQueries({ queryKey: ["access"] });
            void navigate(ROLES_PATH, SAVED);
        },
    };
}

function NewRole({ data }: { data: AccessData }) {
    const t = useT();
    const { common, done } = useCommon(data, t("admin:access.role.created"));
    return (
        <AccessEditor
            {...common}
            start={writeDocument(NEW_ROLE)}
            title={t("admin:access.role.new")}
            subtitle={t("admin:access.role.newSubtitle")}
            saveLabel={t("admin:access.role.create")}
            save={async (text) => {
                await createRole(text);
                done();
            }}
            fields={(doc, change) => <RoleFields doc={doc} change={change} isNew />}
        />
    );
}

function ChangeRole({ slug, data }: { slug: string; data: AccessData }) {
    const t = useT();
    const { common, done } = useCommon(data, t("admin:access.role.updated"));
    // Read once: a later state would take away what is being edited.
    const role = useQuery({
        queryKey: qk.roleDocument(slug),
        queryFn: () => getRoleDocument(slug),
        staleTime: Infinity,
        gcTime: 0,
    });
    if (!role.data) return <StateView state="loading" error={role.error} onRetry={role.refetch} />;
    const { value, etag } = role.data;
    const name = translated("common:roles", slug, value.name);
    return (
        <AccessEditor
            {...common}
            key={etag}
            target={{ role: slug }}
            start={writeDocument(value.document as unknown as AccessDocument)}
            title={t(value.is_builtin ? "admin:access.role.editBuiltin" : "admin:access.role.edit", { role: name })}
            subtitle={value.is_builtin ? t("admin:access.role.editBuiltinNote") : <span className="font-mono">{slug}</span>}
            saveLabel={t("common:actions.save")}
            save={async (text) => {
                await changeRole(slug, text, etag);
                done();
            }}
            reload={() => role.refetch({ throwOnError: true })}
            fields={(doc, change) => <RoleFields doc={doc} change={change} fixed={value.is_builtin} />}
        />
    );
}

interface FieldsProps {
    doc: AccessDocument;
    change: (part: Partial<AccessDocument>) => void;
    isNew?: boolean;
    /** A built-in role keeps its name and where it can be given. */
    fixed?: boolean;
}

function RoleFields({ doc, change, isNew = false, fixed = false }: FieldsProps) {
    const t = useT();
    return (
        <>
            <div className="grid items-start gap-4 sm:grid-cols-2">
                <Field label={t("common:labels.name")}>
                    <Input
                        placeholder={t("admin:access.role.example")}
                        value={doc.name}
                        maxLength={NAME_MAX}
                        disabled={fixed}
                        onChange={(e) => change({ name: e.target.value })}
                    />
                </Field>
                {isNew && (
                    <Field label={t("common:labels.slug")} hint={t("admin:access.role.slugNote")}>
                        {/* i18n-ignore: an example of a slug */}
                        <Input value={doc.slug} maxLength={NAME_MAX} placeholder="oncall" onChange={(e) => change({ slug: e.target.value })} />
                    </Field>
                )}
            </div>
            <Field label={t("common:labels.descriptionOptional")}>
                <Input
                    value={doc.description ?? ""}
                    onChange={(e) => change({ description: e.target.value || undefined })}
                />
            </Field>
            <fieldset className="grid gap-1">
                <legend className="mb-2 text-sm font-medium">{t("admin:access.role.where")}</legend>
                <CheckboxLabel checked={doc.is_project ?? false} disabled={fixed} onChange={(is_project) => change({ is_project })}>
                    {t("admin:access.role.project")}
                </CheckboxLabel>
                <CheckboxLabel checked={doc.is_global ?? false} disabled={fixed} onChange={(is_global) => change({ is_global })}>
                    {t("admin:access.role.global")}
                </CheckboxLabel>
            </fieldset>
            {(doc.is_project || doc.host_user) && !fixed && (
                <Field label={t("admin:access.role.hostUser")} hint={t("admin:access.role.hostUserNote")}>
                    <Input
                        className="font-mono sm:max-w-80"
                        value={doc.host_user ?? ""}
                        placeholder={t("admin:access.role.agentUser")}
                        spellCheck={false}
                        autoCapitalize="none"
                        autoComplete="off"
                        onChange={(e) => change({ host_user: e.target.value || undefined })}
                    />
                </Field>
            )}
        </>
    );
}
