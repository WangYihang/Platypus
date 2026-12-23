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
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    onOpenChange: (o: boolean) => void;
    onIssued: (r: IssueInstallResponse) => void;
    projectID: string;
}

// A URL leaves out the usual port, but agents need one.
const withPort = (u: URL) => `${u.hostname}:${u.port || "443"}`;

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
    const t = useT();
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
        const signedInAt = session ? withPort(new URL(session.serverURL)) : "";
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
                title={t("enrollment:install.generate")}
                description={t("enrollment:form.installHint")}
                submitLabel={t("enrollment:form.generate")}
                onSubmit={form.handleSubmit(submit)}
            >
                <FormRow
                    control={form.control}
                    name="server_endpoint"
                    label={t("enrollment:form.dial")}
                    description={t("enrollment:form.dialHint")}
                >
                    {(field) => <Input autoFocus placeholder="203.0.113.5:13337" {...field} />}
                </FormRow>
                <PlatformPickerField form={form} platforms={platforms} />
                <FormRow
                    control={form.control}
                    name="ttl_seconds"
                    label={t("enrollment:form.ttl")}
                    description={ttl ? t("enrollment:form.installTtlIs", { time: formatSeconds(ttl) }) : t("enrollment:form.installTtl")}
                >
                    {(field) => <NumberInput placeholder={t("enrollment:form.installTtlExample")} {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="max_uses"
                    label={t("enrollment:form.maxUses")}
                    description={t("enrollment:form.installUses")}
                >
                    {(field) => <NumberInput placeholder="1" {...field} />}
                </FormRow>
                <div className="grid gap-1.5">
                    <CheckboxLabel
                        checked={autoApprove ?? false}
                        onChange={(v) => form.setValue("auto_approve", v)}
                    >
                        {t("enrollment:form.skipApproval")}
                    </CheckboxLabel>
                    <p className="text-xs text-text-muted">
                        <Trans k="enrollment:form.skipApprovalLong" parts={{ code: <Mono /> }} />
                    </p>
                </div>
            </FormDialog>
        </Form>
    );
}
