import { useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { Input } from "@/components/ui/input";
import { type AlertChannel, type AlertChannelFields, type ChannelKind, createAlertChannel, updateAlertChannel } from "@/lib/api";

import { CHANNEL_KINDS } from "./kinds";

const KIND_OPTIONS = Object.entries(CHANNEL_KINDS).map(([value, { label }]) => ({ value, label }));

// AlertChannelDialog adds a channel or edits one. What is stored of the
// URL and the key never comes back, so an empty field keeps it.
export default function AlertChannelDialog({
    projectID,
    channel,
    onClose,
    onSaved,
}: {
    projectID: string;
    channel: AlertChannel | null;
    onClose: () => void;
    onSaved: () => unknown;
}) {
    const [kind, setKind] = useState<ChannelKind>(channel?.kind ?? "slack");
    const [name, setName] = useState(channel?.name ?? "");
    const [url, setURL] = useState("");
    // null removes the stored key.
    const [key, setKey] = useState<string | null>("");
    const { signing, urlHint } = CHANNEL_KINDS[kind];

    async function save() {
        const fields: AlertChannelFields = {
            name: name.trim(),
            settings: {
                ...(url.trim() && { url: url.trim() }),
                ...(signing && key !== "" && { signing_key: key?.trim() ?? "" }),
            },
        };
        await (channel ? updateAlertChannel(projectID, channel.id, fields) : createAlertChannel(projectID, { ...fields, kind }));
        toast.success(channel ? "Channel saved" : "Channel added. Choose it in the rules that should send to it");
        await onSaved();
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={channel ? "Edit channel" : "Add channel"}
            description="Messages name hosts, accounts, IP addresses and key fingerprints. The receiver should be one you trust with these."
            submitLabel={channel ? "Save" : "Add channel"}
            submitDisabled={!name.trim() || (!channel && !url.trim())}
            onSubmit={save}
            data-testid="alert-channel-dialog"
        >
            {!channel && (
                <Field label="Kind">
                    <OptionSelect aria-label="Kind" value={kind} onChange={(k) => setKind(k as ChannelKind)} options={KIND_OPTIONS} />
                </Field>
            )}
            <Field label="Name" required>
                <Input value={name} maxLength={100} placeholder="On call" onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field
                label="URL"
                required={!channel}
                hint={channel ? `Leave empty to keep the one at ${channel.target}.` : `${urlHint} It is stored encrypted; later only its host is shown.`}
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
            {signing && <SigningKey stored={!!channel?.settings.includes("signing_key")} hint={signing} value={key} onChange={setKey} />}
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
