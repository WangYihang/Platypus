import { useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { Input } from "@/components/ui/input";
import { type AlertWebhook, type AlertWebhookFields, type WebhookFormat, createAlertWebhook, updateAlertWebhook } from "@/lib/api";

import { WEBHOOK_FORMATS } from "./kinds";

const FORMAT_OPTIONS = Object.entries(WEBHOOK_FORMATS).map(([value, { label }]) => ({ value, label }));

// AlertWebhookDialog adds a webhook or edits one. What is stored of the
// URL and the key never comes back, so an empty field keeps it.
export default function AlertWebhookDialog({
    projectID,
    webhook,
    onClose,
    onSaved,
}: {
    projectID: string;
    webhook: AlertWebhook | null;
    onClose: () => void;
    onSaved: () => unknown;
}) {
    const [format, setFormat] = useState<WebhookFormat>(webhook?.format ?? "slack");
    const [name, setName] = useState(webhook?.name ?? "");
    const [url, setURL] = useState("");
    // null removes the stored key.
    const [key, setKey] = useState<string | null>("");
    const { signing, urlHint } = WEBHOOK_FORMATS[format];

    async function save() {
        const fields: AlertWebhookFields = {
            name: name.trim(),
            ...(url.trim() && { url: url.trim() }),
            ...(signing && key !== "" && { signing_key: key?.trim() ?? "" }),
        };
        await (webhook ? updateAlertWebhook(projectID, webhook.id, fields) : createAlertWebhook(projectID, { ...fields, format }));
        toast.success(webhook ? "Webhook saved" : "Webhook added. Choose it in the rules that should send to it");
        await onSaved();
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={webhook ? "Edit webhook" : "Add webhook"}
            description="Messages name hosts, accounts, IP addresses and key fingerprints. The receiver should be one you trust with these."
            submitLabel={webhook ? "Save" : "Add webhook"}
            submitDisabled={!name.trim() || (!webhook && !url.trim())}
            onSubmit={save}
            data-testid="alert-webhook-dialog"
        >
            {!webhook && (
                <Field label="Format">
                    <OptionSelect aria-label="Format" value={format} onChange={(f) => setFormat(f as WebhookFormat)} options={FORMAT_OPTIONS} />
                </Field>
            )}
            <Field label="Name" required>
                <Input value={name} maxLength={100} placeholder="On-call channel" onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field
                label="URL"
                required={!webhook}
                hint={webhook ? `Leave empty to keep the one at ${webhook.host}.` : `${urlHint} It is stored encrypted; later only its host is shown.`}
            >
                <Input
                    className="font-mono"
                    type="url"
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="https://"
                    value={url}
                    onChange={(e) => setURL(e.target.value)}
                />
            </Field>
            {signing && <SigningKey stored={!!webhook?.signed} hint={signing} value={key} onChange={setKey} />}
        </FormDialog>
    );
}

function SigningKey({
    stored,
    hint,
    value,
    onChange,
}: {
    stored: boolean;
    hint: string;
    value: string | null;
    onChange: (value: string | null) => void;
}) {
    return (
        <>
            <Field label="Signing key" hint={stored ? "Leave empty to keep the one that is stored." : hint}>
                <Input
                    type="password"
                    autoComplete="new-password"
                    value={value ?? ""}
                    disabled={value === null}
                    onChange={(e) => onChange(e.target.value)}
                />
            </Field>
            {stored && (
                <CheckboxLabel checked={value === null} onChange={(remove) => onChange(remove ? null : "")}>
                    Remove the signing key
                </CheckboxLabel>
            )}
        </>
    );
}
