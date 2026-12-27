import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import EndField from "@/components/EndField";
import FormDialog from "@/components/FormDialog";
import HostsField from "@/components/HostsField";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import RoleSelect from "@/components/RoleSelect";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { type Project, type ProjectMember, type RoleChoice, addProjectMember, listUsers } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { useMemberChange } from "@/lib/useRoles";
import { roleDescription } from "@/lib/roleDescription";
import { t, useT } from "@/i18n";
import type { StillHere } from "@/components/useAction";

const schema = z.object({
    user: z.string().trim().min(1, { error: () => t("settings:addMember.userRequired") }),
    role: z.string().min(1, { error: () => t("settings:addMember.roleRequired") }),
});

// AddMemberDialog adds a user to the project: from the list for those who
// may see the server's users, by exact name for others. Mount it to open
// it.
export default function AddMemberDialog({
    project,
    members,
    roles,
    maxEnd,
    onClose,
}: {
    project: Project;
    members: readonly ProjectMember[] | undefined;
    roles: readonly RoleChoice[] | undefined;
    /** The end of the caller's own access: they can give none that is later. */
    maxEnd: string | undefined;
    onClose: () => void;
}) {
    const t = useT();
    const seesUsers = useAccess(project.id).can("admin:users");
    const memberChange = useMemberChange();
    // Set by "Add another" for the submit it makes: the dialog stays open.
    const another = useRef(false);
    const [endsAt, setEndsAt] = useState(maxEnd);
    const [hosts, setHosts] = useState<string[]>();
    const form = useForm<z.infer<typeof schema>>({
        resolver: zodResolver(schema),
        defaultValues: { user: "", role: "viewer" },
    });
    const users = useQuery({ queryKey: qk.adminUsers(), queryFn: listUsers, enabled: seesUsers });
    const candidates = (users.data ?? []).filter((u) => !members?.some((m) => m.user_id === u.id));

    function submit(here: StillHere) {
        const again = another.current;
        another.current = false;
        return form.handleSubmit((v) => add(v, again, here))();
    }

    async function add({ user, role }: z.infer<typeof schema>, again: boolean, here: StillHere) {
        await memberChange(
            project.id,
            addProjectMember(project.id, seesUsers ? { user_id: user } : { username: user }, role, endsAt, hosts),
            t("settings:addMember.added"),
        );
        if (again && here()) form.reset({ user: "", role });
        else if (here()) onClose();
    }

    const role = useWatch({ control: form.control, name: "role" });
    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title={t("settings:addMember.title")}
                description={t("settings:addMember.description", { project: project.name })}
                submitLabel={t("common:actions.add")}
                submitDisabled={hosts?.length === 0}
                onSubmit={submit}
                extraActions={
                    <Button
                        type="submit"
                        variant="outline"
                        disabled={hosts?.length === 0}
                        onClick={() => {
                            another.current = true;
                        }}
                        title={t("settings:addMember.anotherHint")}
                    >
                        {t("settings:addMember.another")}
                    </Button>
                }
            >
                <InlineError error={users.error} what={t("settings:addMember.usersFailed")} />
                {seesUsers ? (
                    <FormRow control={form.control} name="user" label={t("common:labels.user")}>
                        {(field) => (
                            <OptionSelect
                                placeholder={t("settings:addMember.selectUser")}
                                options={candidates.map((u) => ({ value: u.id, label: u.username }))}
                                {...field}
                            />
                        )}
                    </FormRow>
                ) : (
                    <FormRow
                        control={form.control}
                        name="user"
                        label={t("settings:addMember.userName")}
                        description={t("settings:addMember.userNameHint")}
                    >
                        {(field) => <Input autoFocus autoComplete="off" {...field} />}
                    </FormRow>
                )}
                <FormRow
                    control={form.control}
                    name="role"
                    label={t("settings:addMember.role")}
                    description={roleDescription(roles?.find((r) => r.slug === role))}
                >
                    {(field) => <RoleSelect roles={roles} {...field} />}
                </FormRow>
                <HostsField projectID={project.id} value={hosts} onChange={setHosts} />
                <div className="grid gap-1.5 text-sm">
                    <span className="font-medium">{t("common:end.label")}</span>
                    <EndField value={endsAt} onChange={setEndsAt} max={maxEnd} />
                </div>
            </FormDialog>
        </Form>
    );
}
