import { useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import FormDialog from "@/components/FormDialog";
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

const schema = z.object({
    user: z.string().trim().min(1, "Choose a user"),
    role: z.string().min(1, "Choose a role"),
});

// AddMemberDialog adds a user to the project: from the list for those who
// may see the server's users, by exact name for others. Mount it to open
// it.
export default function AddMemberDialog({
    project,
    members,
    roles,
    onClose,
}: {
    project: Project;
    members: readonly ProjectMember[] | undefined;
    roles: readonly RoleChoice[] | undefined;
    onClose: () => void;
}) {
    const seesUsers = useAccess(project.id).can("admin:users");
    const memberChange = useMemberChange();
    // Set by "Add another" for the submit it makes: the dialog stays open.
    const another = useRef(false);
    const form = useForm<z.infer<typeof schema>>({
        resolver: zodResolver(schema),
        defaultValues: { user: "", role: "viewer" },
    });
    const users = useQuery({ queryKey: qk.adminUsers(), queryFn: listUsers, enabled: seesUsers });
    const candidates = (users.data ?? []).filter((u) => !members?.some((m) => m.user_id === u.id));

    function submit() {
        const again = another.current;
        another.current = false;
        return form.handleSubmit((v) => add(v, again))();
    }

    async function add({ user, role }: z.infer<typeof schema>, again: boolean) {
        await memberChange(
            project.id,
            addProjectMember(project.id, seesUsers ? { user_id: user } : { username: user }, role),
            "Member added",
        );
        if (again) form.reset({ user: "", role });
        else onClose();
    }

    const role = useWatch({ control: form.control, name: "role" });
    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title="Add project member"
                description={`Give an existing user access to ${project.name}.`}
                submitLabel="Add"
                onSubmit={submit}
                extraActions={
                    <Button
                        type="submit"
                        variant="outline"
                        onClick={() => {
                            another.current = true;
                        }}
                        title="Add this member and keep the dialog open"
                    >
                        Add another
                    </Button>
                }
            >
                <InlineError error={users.error} what="Could not load users" />
                {seesUsers ? (
                    <FormRow control={form.control} name="user" label="User">
                        {(field) => (
                            <OptionSelect
                                placeholder="Select a user"
                                options={candidates.map((u) => ({ value: u.id, label: u.username }))}
                                {...field}
                            />
                        )}
                    </FormRow>
                ) : (
                    <FormRow
                        control={form.control}
                        name="user"
                        label="User name"
                        description="The exact name they sign in with. Ask them, or a server admin."
                    >
                        {(field) => <Input autoFocus autoComplete="off" {...field} />}
                    </FormRow>
                )}
                <FormRow
                    control={form.control}
                    name="role"
                    label="Project role"
                    description={roles?.find((r) => r.slug === role)?.description}
                >
                    {(field) => <RoleSelect roles={roles} {...field} />}
                </FormRow>
            </FormDialog>
        </Form>
    );
}
