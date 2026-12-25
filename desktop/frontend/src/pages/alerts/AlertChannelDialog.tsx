import { type ReactNode, useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { ZoneField, ownZone } from "@/components/ScheduleFields";
import { Alert } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { type AlertChannel, type AlertChannelFields, type AlertChannels, type ChannelEvent, type ChannelKind, createAlertChannel, updateAlertChannel } from "@/lib/api";

import MessageExample from "./MessageExample";
import WeeklySummary from "./WeeklySummary";
import { ABOUT_HOSTS, CHANNEL_EVENTS, CHANNEL_KINDS, type ChannelSetting, HOST_DETAILS, WEEKLY_REPORT, eventLabel } from "./kinds";
import { LANGUAGE_OPTIONS, type Language, language, t, useT } from "@/i18n";

const isAboutHosts = (s: ChannelSetting) => ABOUT_HOSTS.includes(s);

const kindOptions = () => Object.entries(CHANNEL_KINDS).map(([value, { label }]) => ({ value, label }));

type Values = Record<string, string | null>;

// known are the values that can be edited in place.
function known(channel: AlertChannel | null): Values {
    if (!channel) return {};
    const { settings } = CHANNEL_KINDS[channel.kind];
    return Object.fromEntries([
        ...settings.filter((s) => s.shown).map((s) => [s.name, channel.target]),
        ...settings.filter((s) => s.onOff && channel.settings.includes(s.name)).map((s) => [s.name, "true"]),
    ]);
}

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

// isMissing: an empty field keeps what is stored, unless it showed it.
function isMissing(settings: readonly ChannelSetting[], values: Values, isNew: boolean): boolean {
    return settings.some((s) => (isNew || s.shown) && !s.optional && !values[s.name]?.trim());
}

type Start = Pick<AlertChannel, "kind" | "name" | "host_events" | "events" | "language" | "time_zone" | "weekly_summary">;

// fresh is a new channel: it starts with the language its maker reads, and
// their time zone when the server has none.
const fresh = (zone?: string): Start => ({ kind: "slack", name: "", host_events: false, events: [], language: language(), time_zone: zone || ownZone() });

// AlertChannelDialog adds a channel or edits one. The stored settings
// never come back, so an empty field keeps its one.
export default function AlertChannelDialog({
    projectID,
    channel,
    serverBot,
    serverZone,
    unavailableKinds,
    onClose,
    onSaved,
}: {
    projectID: string;
    channel: AlertChannel | null;
    /** The server has a bot that is told of all hosts. */
    serverBot?: boolean;
    /** The time zone the server gives a new channel, when somebody chose one. */
    serverZone?: string;
    /** Kinds the server cannot send to, with the reason. */
    unavailableKinds?: AlertChannels["unavailable"];
    onClose: () => void;
    onSaved: () => unknown;
}) {
    const t = useT();
    const [start] = useState<Start>(() => channel ?? fresh(serverZone));
    const [kind, setKind] = useState(start.kind);
    const [name, setName] = useState(start.name);
    // By name; null removes a stored one.
    const [values, setValues] = useState<Values>(() => known(channel));
    const [hostEvents, setHostEvents] = useState(start.host_events);
    const [events, setEvents] = useState<readonly ChannelEvent[]>(start.events);
    const [weekly, setWeekly] = useState(start.weekly_summary);
    const [messages, setMessages] = useState<Language>(start.language);
    const [zone, setZone] = useState(start.time_zone);
    // JSON is for programs and always English.
    const hasLanguage = kind !== "json";
    const { settings } = CHANNEL_KINDS[kind];
    const set = (setting: string, value: string | null) => setValues((v) => ({ ...v, [setting]: value }));
    const about = <Switches of={settings.filter(isAboutHosts)} values={values} onChange={set} />;
    const unavailable = (!channel && unavailableKinds?.[kind]) || undefined;

    const complete = [name.trim(), !isMissing(settings, values, !channel), weekly?.at !== "", zone.trim()].every(Boolean);

    async function save() {
        const fields: AlertChannelFields = {
            name: name.trim(),
            host_events: hostEvents,
            events: [...events],
            time_zone: zone.trim(),
            weekly_summary: weekly ?? {},
            settings: given(settings, values),
            ...(hasLanguage && { language: messages }),
        };
        await (channel ? updateAlertChannel(projectID, channel.id, fields) : createAlertChannel(projectID, { ...fields, kind }));
        toast.success(t(channel ? "alerts:channel.saved" : "alerts:channel.added"));
        await onSaved();
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t(channel ? "alerts:channel.edit" : "alerts:channel.add")}
            description={t("alerts:channel.trust")}
            submitLabel={t(channel ? "common:actions.save" : "alerts:channel.add")}
            submitDisabled={!complete || !!unavailable}
            onSubmit={save}
            data-testid="alert-channel-dialog"
        >
            {!channel && (
                <>
                    <Field label={t("alerts:channel.kind")}>
                        <OptionSelect
                            aria-label={t("alerts:channel.kind")}
                            value={kind}
                            onChange={(k) => setKind(k as ChannelKind)}
                            options={kindOptions()}
                        />
                    </Field>
                    <KindNotes kind={kind} unavailable={unavailable} />
                </>
            )}
            <Field label={t("alerts:column.name")} required>
                <Input value={name} maxLength={100} placeholder={t("alerts:channel.nameExample")} onChange={(e) => setName(e.target.value)} />
            </Field>
            {settings.filter((s) => !s.onOff).map((s) => (
                <Setting key={s.name} setting={s} channel={channel} value={values[s.name]} onChange={(value) => set(s.name, value)} />
            ))}
            {hasLanguage && (
                <Field label={t("alerts:channel.language")}>
                    <OptionSelect
                        aria-label={t("alerts:channel.language")}
                        value={messages}
                        onChange={(l) => setMessages(l as Language)}
                        options={LANGUAGE_OPTIONS}
                    />
                </Field>
            )}
            <ZoneField value={zone} hint={t("alerts:channel.zoneHint")} onChange={setZone} />
            <HostEvents checked={hostEvents} onChange={setHostEvents} serverBot={serverBot} />
            {hostEvents && kind !== "json" && about}
            <OtherEvents chosen={events} onChange={setEvents} />
            <WeeklySummary
                schedule={weekly}
                onChange={setWeekly}
                report={!!values[WEEKLY_REPORT]}
                onReport={(on) => set(WEEKLY_REPORT, on ? "true" : null)}
                canReport={settings.some((s) => s.name === WEEKLY_REPORT)}
            />
            <Switches of={settings.filter((s) => s.name === HOST_DETAILS)} values={values} onChange={set} />
            {values[HOST_DETAILS] && about}
            {kind === "json" && <MessageExample hostEvents={hostEvents} events={events} weekly={!!weekly} details={!!values[HOST_DETAILS]} />}
        </FormDialog>
    );
}

function KindNotes({ kind, unavailable }: { kind: ChannelKind; unavailable?: string }) {
    const t = useT();
    const { label, help } = CHANNEL_KINDS[kind];
    if (unavailable) {
        return (
            <Alert title={t("alerts:channel.unavailable", { kind: label })}>
                {t("alerts:channel.unavailableWhy", { why: unavailable })}
            </Alert>
        );
    }
    if (!help) return null;
    return (
        <Alert title={t("alerts:channel.setUp")}>
            <ol className="list-decimal pl-4 [overflow-wrap:anywhere]">
                {help.map((step) => (
                    <li key={step}>{t(step)}</li>
                ))}
            </ol>
        </Alert>
    );
}

interface Box {
    checked: boolean;
    onChange: (checked: boolean) => void;
}

function Switchable({ label, hint, ...box }: Box & { label: string; hint: ReactNode }) {
    return (
        <div className="grid gap-1">
            <CheckboxLabel {...box}>{label}</CheckboxLabel>
            <p className="text-xs text-text-muted">{hint}</p>
        </div>
    );
}

function Switches({ of, values, onChange }: { of: readonly ChannelSetting[]; values: Values; onChange: (name: string, value: string | null) => void }) {
    const t = useT();
    return of.map((s) => (
        <Switchable key={s.name} label={s.label} hint={t(s.hint)} checked={!!values[s.name]} onChange={(on) => onChange(s.name, on ? "true" : null)} />
    ));
}

function HostEvents({ serverBot, ...box }: Box & { serverBot?: boolean }) {
    const t = useT();
    const hint = t("alerts:channel.hostEventsHint") + (serverBot ? t("common:space") + t("alerts:channel.serverBot") : "");
    return <Switchable label={t("alerts:channel.hostEvents")} hint={hint} {...box} />;
}

function OtherEvents({ chosen, onChange }: { chosen: readonly ChannelEvent[]; onChange: (events: readonly ChannelEvent[]) => void }) {
    const t = useT();
    return (
        <fieldset className="grid gap-1">
            <legend className="mb-1 text-sm font-medium">{t("alerts:channel.otherEvents")}</legend>
            {CHANNEL_EVENTS.map((event) => (
                <CheckboxLabel
                    key={event}
                    checked={chosen.includes(event)}
                    onChange={(on) => onChange(on ? [...chosen, event] : chosen.filter((e) => e !== event))}
                >
                    {eventLabel(event)}
                </CheckboxLabel>
            ))}
            <p className="text-xs text-text-muted">{t("alerts:channel.otherEventsHint")}</p>
        </fieldset>
    );
}

const keepHint = (s: ChannelSetting, target = "") =>
    s.target ? t("alerts:channel.keepTarget", { target }) : t("alerts:channel.keepStored");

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
    const t = useT();
    const stored = !s.shown && channel?.settings.includes(s.name);
    return (
        <>
            <Field label={s.label} required={(!channel || s.shown) && !s.optional} hint={stored ? keepHint(s, channel?.target) : t(s.hint)}>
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
                    {t("alerts:channel.removeSetting", { what: s.label.toLowerCase() })}
                </CheckboxLabel>
            )}
        </>
    );
}
