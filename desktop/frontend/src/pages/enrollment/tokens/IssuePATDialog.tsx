import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";

import {
    IssueEnrollmentTokenResponse,
    issueEnrollmentToken,
} from "../../../lib/api";
import { formatSeconds } from "../../../lib/time";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";

import { PATFormValues, patSchema } from "../schemas";
import FormDialog from "@/components/FormDialog";
import NumberInput from "@/components/NumberInput";

interface Props {
    open: boolean;
    onOpenChange: (o: boolean) => void;
    onIssued: (r: IssueEnrollmentTokenResponse) => void;
    projectID: string;
}

// IssuePATDialog issues a raw enrollment token for CI / scripted
// flows. Most operators should prefer the install-command surface
// (IssueInstallDialog or the EnrollAgentWizard); this exists for the
// uncommon case where the agent host can't run a curl|sh shape.
export default function IssuePATDialog({
    open,
    onOpenChange,
    onIssued,
    projectID,
}: Props) {
    const form = useForm<PATFormValues>({
        resolver: zodResolver(patSchema),
        // Same rationale as IssueInstallDialog — flag bad numeric
        // values on blur instead of waiting for submit.
        mode: "onBlur",
        defaultValues: { description: "", binding_machine_id: "" },
    });

    const ttl = useWatch({ control: form.control, name: "ttl_seconds" });

    async function submit(v: PATFormValues) {
        onIssued(await issueEnrollmentToken(projectID, v));
        form.reset();
    }

    return (
        <Form {...form}>
            <FormDialog
                open={open}
                onOpenChange={onOpenChange}
                title="Issue an enrollment token"
                description="Raw token an agent can submit at /enroll. Use this when you need the bare credential for a CI / scripted flow that can't run the install command shape."
                submitLabel="Issue"
                onSubmit={form.handleSubmit(submit)}
            >
                <FormRow
                    control={form.control}
                    name="description"
                    label="Description"
                    description="Free-form note shown in the list."
                >
                    {(field) => <Input autoFocus placeholder="Deploy for web-01" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="ttl_seconds"
                    label="Expires in (seconds)"
                    description={`How long the enrollment token stays valid. ${ttl ? `= ${formatSeconds(ttl)}` : "Default 3600 (= 1h)."}`}
                >
                    {(field) => <NumberInput placeholder="3600 (= 1h)" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="max_uses"
                    label="Max uses"
                    description="Default 1 (single-use)."
                >
                    {(field) => <NumberInput placeholder="1" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="binding_machine_id"
                    label="Restrict to machine"
                    description={
                        <>
                            Optional. Paste the host's <code>/etc/machine-id</code> contents to lock this
                            enrollment token to that one host — useful for long-lived tokens, since a stolen
                            token cannot be replayed elsewhere. Leave empty for short-lived tokens you don't
                            plan to reuse.
                        </>
                    }
                >
                    {(field) => <Input placeholder="machine-id (optional)" {...field} />}
                </FormRow>
            </FormDialog>
        </Form>
    );
}
