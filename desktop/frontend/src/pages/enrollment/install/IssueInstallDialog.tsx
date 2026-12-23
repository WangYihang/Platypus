import { useEffect } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";

import Mono from "../../../components/Mono";
import {
    IssueInstallResponse,
    getServerInfo,
    issueInstallArtifact,
} from "../../../lib/api";
import { getSession } from "../../../lib/auth";
import { formatSeconds } from "../../../lib/time";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";

import PlatformPickerField from "../PlatformPickerField";
import { useInstallPlatforms } from "../platforms";
import { InstallFormValues, installSchema } from "../schemas";
import FormDialog from "@/components/FormDialog";
import NumberInput from "@/components/NumberInput";
import CheckboxLabel from "@/components/CheckboxLabel";

interface Props {
    open: boolean;
    onOpenChange: (o: boolean) => void;
    onIssued: (r: IssueInstallResponse) => void;
    projectID: string;
}

// IssueInstallDialog is the management-page form for generating a new
// install command. Distinct from the four-step EnrollAgentWizard on
// FleetPage — that flow is for day-to-day onboarding; this dialog is
// for power users on the management surface (Audit → Enrollment) who
// want every option visible at once.
export default function IssueInstallDialog({
    open,
    onOpenChange,
    onIssued,
    projectID,
}: Props) {
    // Shared producer — see platforms.ts. This and EnrollAgentWizard
    // each built the same four-case state by hand.
    const platforms = useInstallPlatforms(open);

    const form = useForm<InstallFormValues>({
        resolver: zodResolver(installSchema),
        // onBlur revalidation surfaces "must be a positive integer"
        // immediately after the user leaves the TTL field instead of
        // waiting for submit — matters most for the numeric inputs
        // where a typo is silently accepted until dismissal.
        mode: "onBlur",
        defaultValues: {
            server_endpoint: "",
            target_os: "",
            target_arch: "",
            auto_approve: false,
        },
    });

    // Live (os, arch) list from the active channel's manifest.

    // Pre-fill server_endpoint with the server's public_addr and load
    // the platform list whenever the dialog opens. Both are best-effort
    // — when /info or public_addr are unavailable we fall back to the
    // address one signed in at so the user isn't staring at an empty
    // field. They can still edit it before submitting.
    useEffect(() => {
        if (!open) return;
        // Not the page's own address: that of the desktop app is no server.
        const session = getSession();
        const signedInAt = session ? new URL(session.serverURL).host : "";
        getServerInfo()
            .then((info) => {
                const endpoint = info.public_addr || signedInAt;
                if (endpoint) form.setValue("server_endpoint", endpoint);
            })
            .catch(() => {
                if (signedInAt) {
                    form.setValue("server_endpoint", signedInAt);
                }
            });
    }, [open, form]);

    const ttl = useWatch({ control: form.control, name: "ttl_seconds" });
    const autoApprove = useWatch({ control: form.control, name: "auto_approve" });

    async function submit(v: InstallFormValues) {
        onIssued(await issueInstallArtifact(projectID, v));
        form.reset();
    }

    return (
        <Form {...form}>
            <FormDialog
                open={open}
                onOpenChange={onOpenChange}
                title="Generate install command"
                description="`curl ... | sh` bootstrap that issues a fresh enrollment token on every fetch. One-shot by default; raise max uses for a reusable fleet install link."
                submitLabel="Generate"
                onSubmit={form.handleSubmit(submit)}
            >
                <FormRow
                    control={form.control}
                    name="server_endpoint"
                    label="Agent should dial"
                    description="host:port agents dial; defaults to this server's unified ingress address"
                >
                    {(field) => <Input autoFocus placeholder="203.0.113.5:13337" {...field} />}
                </FormRow>
                <PlatformPickerField form={form} platforms={platforms} />
                <FormRow
                    control={form.control}
                    name="ttl_seconds"
                    label="Expires in (seconds)"
                    description={`How long the install URL stays valid. ${ttl ? `= ${formatSeconds(ttl)}` : "Default 300 (= 5m). Use 2592000 for 30d or 31536000 for 1y."}`}
                >
                    {(field) => <NumberInput placeholder="300 (= 5m)" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="max_uses"
                    label="Max uses"
                    description="How many times this install URL can be fetched. Each fetch mints a fresh single-use enrollment token. Default 1 (one-shot); set higher for a reusable install link."
                >
                    {(field) => <NumberInput placeholder="1" {...field} />}
                </FormRow>
                <div className="grid gap-1.5">
                    <CheckboxLabel
                        checked={autoApprove ?? false}
                        onChange={(v) => form.setValue("auto_approve", v)}
                    >
                        Skip admin approval (automation)
                    </CheckboxLabel>
                    <p className="text-xs text-text-muted">
                        When off (default), the host that uses this install link lands in <Mono>pending</Mono> and
                        an admin has to approve it under Approvals before the agent can open a link. Turn on for
                        unattended flows (Ansible, CI, cloud-init) where there's no human-in-the-loop step.
                    </p>
                </div>
            </FormDialog>
        </Form>
    );
}
