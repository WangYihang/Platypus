import { useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { Alert } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { type AlertChannel, type AlertChannelFields, type ChannelKind, createAlertChannel, updateAlertChannel } from "@/lib/api";

import { CHANNEL_KINDS, type ChannelSetting } from "./kinds";

const KIND_OPTIONS = Object.entries(CHANNEL_KINDS).map(([value, { label }]) => ({ value, label }));

type Values = Record<string, string | null>;

// given is what to send of the settings of a kind: what was typed, and ""
// for one to remove.
function given(settings: readonly ChannelSetting[], values: Values): Record<string, string> {
    const out: Record<string, string> = {};
    for (const { name } of settings) {
        const value = values[name]?.trim();
        if (value) out[name] = value;
        else if (values[name] === null) out[name] = "";
    }
    return out;
}

// AlertChannelDialog adds a channel or edits one. The stored settings
// never come back, so an empty field keeps its one.
export default function AlertChannelDialog({
    projectID,
    channel,
    serverBot,
    onClose,
    onSaved,
}: {
    projectID: string;
    channel: AlertChannel | null;
    /** The server has a bot that is told of all hosts. */
    serverBot?: boolean;
    onClose: () => void;
    onSaved: () => unknown;
}) {
    const [kind, setKind] = useState<ChannelKind>(channel?.kind ?? "slack");
    const [name, setName] = useState(channel?.name ?? "");
    // By name; null removes a stored one.
    const [values, setValues] = useState<Values>({});
    const [hostEvents, setHostEvents] = useState(channel?.host_events ?? false);
    const { settings, help } = CHANNEL_KINDS[kind];
    const missing = !channel && settings.some((s) => !s.optional && !values[s.name]?.trim());

    async function save() {
        const fields: AlertChannelFields = {
            name: name.trim(),
            host_events: hostEvents,
            settings: given(settings, values),
        };
        await (channel ? updateAlertChannel(projectID, channel.id, fields) : createAlertChannel(projectID, { ...fields, kind }));
        toast.success(channel ? "Channel saved" : "Channel added. Choose it in the rules that should send alerts to it");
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
            submitDisabled={!name.trim() || missing}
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
            {help && !channel && (
                <Alert title="How to set it up">
                    <ol className="list-decimal pl-4 [overflow-wrap:anywhere]">
                        {help.map((step) => (
                            <li key={step}>{step}</li>
                        ))}
                    </ol>
                </Alert>
            )}
            {settings.map((s) => (
                <Setting
                    key={s.name}
                    setting={s}
                    channel={channel}
                    value={values[s.name]}
                    onChange={(value) => setValues((v) => ({ ...v, [s.name]: value }))}
                />
            ))}
            <HostEvents checked={hostEvents} onChange={setHostEvents} serverBot={serverBot} />
        </FormDialog>
    );
}

function HostEvents({ serverBot, ...box }: { checked: boolean; onChange: (checked: boolean) => void; serverBot?: boolean }) {
    return (
        <div className="grid gap-1">
            <CheckboxLabel {...box}>Tell when a host goes online or offline</CheckboxLabel>
            <p className="text-xs text-text-muted">
                Offline is told after a minute without contact. If a rule for offline hosts sends here too, an outage is told twice: at once, and as an
                alert after the minutes of the rule.
                {serverBot && " This server also has its own bot, which is told of all hosts."}
            </p>
        </div>
    );
}

function Setting({
    setting: s,
    channel,
    value = "",
    onChange,
}: {
    setting: ChannelSetting;
    channel: AlertChannel | null;
    value?: string | null;
    onChange: (value: string | null) => void;
}) {
    const stored = !!channel?.settings.includes(s.name);
    const keep = s.target ? `Leave empty to keep ${channel?.target}.` : "Leave empty to keep the one that is stored.";
    return (
        <>
            <Field label={s.label} required={!channel && !s.optional} hint={stored ? keep : s.hint}>
                <Input
                    className={s.secret ? undefined : "font-mono"}
                    type={s.secret ? "password" : "text"}
                    autoComplete={s.secret ? "new-password" : "off"}
                    spellCheck={false}
                    placeholder={s.placeholder}
                    value={value ?? ""}
                    disabled={value === null}
                    onChange={(e) => onChange(e.target.value)}
                />
            </Field>
            {stored && s.optional && (
                <CheckboxLabel checked={value === null} onChange={(remove) => onChange(remove ? null : "")}>
                    Remove the {s.label.toLowerCase()}
                </CheckboxLabel>
            )}
        </>
    );
}
