import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";

import {
    IssueEnrollmentTokenResponse,
    issueEnrollmentToken,
} from "../../../lib/api";
import { formatSeconds } from "../../../lib/time";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";

import { PATFormValues, patSchema } from "../schemas";
import FormDialog from "@/components/FormDialog";
import NumberInput from "@/components/NumberInput";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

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
    const t = useT();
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
                title={t("enrollment:form.tokenTitle")}
                description={t("enrollment:form.tokenHint")}
                submitLabel={t("enrollment:form.issue")}
                onSubmit={() => form.handleSubmit(submit)()}
                stays
            >
                <FormRow
                    control={form.control}
                    name="description"
                    label={t("enrollment:form.note")}
                    description={t("enrollment:form.noteHint")}
                >
                    {(field) => <Input autoFocus maxLength={NAME_MAX} placeholder={t("enrollment:form.noteExample")} {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="ttl_seconds"
                    label={t("enrollment:form.ttl")}
                    description={ttl ? t("enrollment:form.tokenTtlIs", { time: formatSeconds(ttl) }) : t("enrollment:form.tokenTtl")}
                >
                    {(field) => <NumberInput placeholder={t("enrollment:form.tokenTtlExample")} {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="max_uses"
                    label={t("enrollment:form.maxUses")}
                    description={t("enrollment:form.tokenUses")}
                >
                    {(field) => <NumberInput placeholder="1" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="binding_machine_id"
                    label={t("enrollment:form.machine")}
                    description={
                        <Trans k="enrollment:form.machineHint" parts={{ code: <code /> }} />
                    }
                >
                    {(field) => <Input placeholder={t("enrollment:form.machineExample")} {...field} />}
                </FormRow>
            </FormDialog>
        </Form>
    );
}
