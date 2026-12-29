import CheckboxLabel from "@/components/CheckboxLabel";
import type { ChannelKind, HostTemplate } from "@/lib/api";

import Fold from "./Fold";
import HostMessage from "./HostMessage";
import { ABOUT_HOSTS, ADDRESSES, CHANNEL_KINDS, type ChannelSetting, HOST_DETAILS } from "./kinds";
import { type Language, t, useT } from "@/i18n";

/** The settings of a channel by name; null removes a stored one. */
export type Values = Record<string, string | null>;

interface Props {
    projectID: string;
    kind: ChannelKind;
    language: Language;
    zone: string;
    values: Values;
    onChange: (name: string, value: string | null) => void;
    template?: HostTemplate;
    onTemplate: (t?: HostTemplate) => void;
}

/** MessageContent is what messages about hosts say. */
export default function MessageContent({ projectID, kind, language, zone, values, onChange, template, onTemplate }: Props) {
    const t = useT();
    // The details of hosts in JSON always have the addresses.
    const settings = CHANNEL_KINDS[kind].settings.filter((s) => kind !== "json" || s.name !== ADDRESSES);
    const switches = (of: (s: ChannelSetting) => boolean) => <Switches of={settings.filter(of)} values={values} onChange={onChange} />;
    const about = switches((s) => ABOUT_HOSTS.includes(s));
    const hasNone = kind === "json" && !values[HOST_DETAILS];
    return (
        <Fold title={t("alerts:content.title")} on={hasNone ? [] : contentOn(settings, values, template)} none={t(hasNone ? "alerts:content.onlyNames" : "alerts:content.none")}>
            {kind === "json" ? (
                <>
                    {switches((s) => s.name === HOST_DETAILS)}
                    {!hasNone && about}
                </>
            ) : (
                <HostMessage projectID={projectID} settings={{ language, time_zone: zone, ...switchedOn(values) }} template={template} onChange={onTemplate}>
                    {about}
                </HostMessage>
            )}
        </Fold>
    );
}

// contentOn is what is on of what a message about hosts can have, in few words.
const contentOn = (settings: readonly ChannelSetting[], values: Values, template?: HostTemplate) => [
    ...settings.flatMap((s) => (s.adds && values[s.name] ? [t(s.adds)] : [])),
    ...(template ? [t("alerts:content.template")] : []),
];

const switchedOn = (values: Values) => Object.fromEntries(ABOUT_HOSTS.map(({ name }) => [name, !!values[name]]));

interface Box {
    checked: boolean;
    onChange: (checked: boolean) => void;
}

export function Switchable({ label, hint, ...box }: Box & { label: string; hint: string }) {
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
