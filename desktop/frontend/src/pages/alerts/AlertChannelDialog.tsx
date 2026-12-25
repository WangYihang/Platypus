import { type ReactNode, useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { ZoneField, ownZone } from "@/components/ScheduleFields";
import { Alert } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { ALL_PROJECTS, type AlertChannel, type AlertChannelFields, type AlertChannels, type ChannelEvent, type ChannelKind, type ChannelSchedule, type HostTemplate, type SameAddress, type Severity, createAlertChannel, updateAlertChannel } from "@/lib/api";

import HostMessage from "./HostMessage";
import MessageExample from "./MessageExample";
import WeeklySummary from "./WeeklySummary";
import { ABOUT_HOSTS, CHANNEL_EVENTS, CHANNEL_KINDS, type ChannelSetting, HOST_DETAILS, WEEKLY_REPORT, alertsFrom, eventLabel } from "./kinds";
import { severityOptions } from "@/lib/severity";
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

type Start = Pick<AlertChannel, "least_severity" | "kind" | "name" | "host_events" | "events" | "language" | "time_zone" | "weekly_summary" | "host_template">;

// fresh is a new channel: it starts with the language its maker reads, and
// their time zone when the server has none. One of the server is told of hosts.
const fresh = (projectID: string, zone?: string): Start => ({ kind: "slack", name: "", host_events: projectID === ALL_PROJECTS, events: [], language: language(), time_zone: zone || ownZone() });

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
    /** ALL_PROJECTS for a channel of the server. */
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
    const [start] = useState<Start>(() => channel ?? fresh(projectID, serverZone));
    const [kind, setKind] = useState(start.kind);
    const [name, setName] = useState(start.name);
    // By name; null removes a stored one.
    const [values, setValues] = useState<Values>(() => known(channel));
    const [hostEvents, setHostEvents] = useState(start.host_events);
    const [severity, setSeverity] = useState(start.least_severity);
    const [events, setEvents] = useState<readonly ChannelEvent[]>(start.events);
    const [weekly, setWeekly] = useState(start.weekly_summary);
    const [template, setTemplate] = useState(start.host_template);
    const [messages, setMessages] = useState<Language>(start.language);
    const [zone, setZone] = useState(start.time_zone);
    const ofServer = projectID === ALL_PROJECTS;
    // JSON is for programs: always English, and without a template.
    const hasLanguage = kind !== "json";
    const saysOfHosts = hostEvents && hasLanguage;
    const { settings } = CHANNEL_KINDS[kind];
    const set = (setting: string, value: string | null) => setValues((v) => ({ ...v, [setting]: value }));
    const about = <Switches of={settings.filter(isAboutHosts)} values={values} onChange={set} />;
    const unavailable = (!channel && unavailableKinds?.[kind]) || undefined;

    const complete = [name.trim(), !isMissing(settings, values, !channel), weekly?.at !== "", zone.trim(), !unavailable].every(Boolean);

    async function save() {
        const fields: AlertChannelFields = {
            name: name.trim(),
            host_events: hostEvents,
            events: [...events],
            time_zone: zone.trim(),
            ...ownFields(projectID, severity, weekly),
            settings: given(settings, values),
            ...(hasLanguage && { language: messages, host_template: template ?? builtIn(channel) }),
        };
        const saved = await (channel ? updateAlertChannel(projectID, channel.id, fields) : createAlertChannel(projectID, { ...fields, kind }));
        tellSaved(savedText(projectID, !channel), saved);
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
            submitDisabled={!complete}
            wide={saysOfHosts}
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
            {ofServer && <ServerAlerts value={severity} onChange={setSeverity} />}
            <HostEvents checked={hostEvents} onChange={setHostEvents} serverBot={serverBot} />
            {saysOfHosts && (
                <HostMessage projectID={projectID} settings={{ language: messages, time_zone: zone.trim(), ...switchedOn(values) }} template={template} onChange={setTemplate}>
                    {about}
                </HostMessage>
            )}
            <OtherEvents chosen={events} onChange={setEvents} />
            {!ofServer && (
                <WeeklySummary
                    schedule={weekly}
                    onChange={setWeekly}
                    report={!!values[WEEKLY_REPORT]}
                    onReport={(on) => set(WEEKLY_REPORT, on ? "true" : null)}
                    canReport={settings.some((s) => s.name === WEEKLY_REPORT)}
                />
            )}
            <Switches of={settings.filter((s) => s.name === HOST_DETAILS)} values={values} onChange={set} />
            {values[HOST_DETAILS] && about}
            {kind === "json" && <MessageExample hostEvents={hostEvents} events={events} weekly={!!weekly} details={!!values[HOST_DETAILS]} ofServer={ofServer} />}
        </FormDialog>
    );
}

// builtIn removes the template that a channel had.
const builtIn = (channel: AlertChannel | null): HostTemplate | undefined => channel?.host_template && { title: "", text: "" };

const switchedOn = (values: Values) => Object.fromEntries(ABOUT_HOSTS.map(({ name }) => [name, !!values[name]]));

const severityChoices = () => [{ value: "", label: t("alerts:serverChannels.noAlerts") }, ...severityOptions().map(({ value }) => ({ value, label: alertsFrom(value) }))];

// ownFields are those that only channels of the server have, or only the others.
const ownFields = (projectID: string, severity?: Severity, weekly?: ChannelSchedule): AlertChannelFields =>
    projectID === ALL_PROJECTS ? { least_severity: severity ?? ("" as Severity) } : { weekly_summary: weekly ?? {} };

function savedText(projectID: string, isNew: boolean) {
    if (!isNew) return "alerts:channel.saved";
    return projectID === ALL_PROJECTS ? "alerts:serverChannels.added" : "alerts:channel.added";
}

// tellSaved also says which other channels send to the same address.
function tellSaved(text: ReturnType<typeof savedText>, { same_address }: AlertChannel) {
    toast.success(t(text));
    if (same_address) toast.warning(t("alerts:channel.sameAddress", { names: joined(same_address.map(addressOf)) }));
}

const joined = (names: string[]) => names.join(t("common:comma"));

function ServerAlerts({ value = "", onChange }: { value?: string; onChange: (value: Severity) => void }) {
    const t = useT();
    return (
        <Field label={t("alerts:serverChannels.severity")} hint={t("alerts:serverChannels.severityHint")}>
            <OptionSelect aria-label={t("alerts:serverChannels.severity")} value={value} onChange={(v) => onChange(v as Severity)} options={severityChoices()} />
        </Field>
    );
}

const addressOf = ({ name, project }: SameAddress) =>
    project ? t("alerts:channel.ofProject", { name, project }) : t("alerts:channel.ofServer", { name });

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
