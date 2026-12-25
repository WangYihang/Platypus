import dayjs from "dayjs";

import Mono from "@/components/Mono";
import type { AlertMute } from "@/lib/api";
import { ruleName } from "@/lib/sentence";
import { clockTime } from "@/lib/time";
import { type T, t } from "@/i18n";
import { personName } from "@/lib/personName";

/** A time that is there, by the clock. */
export const at = (ms: number) => clockTime(ms) ?? "";

/** From when to when, with the day of the end only if it is another one. */
export const span = (from: number, to: number) => ({ from: at(from), to: dayjs(to).isSame(from, "day") ? dayjs(to).format("HH:mm") : at(to) });

/** The hosts of a mute, as text. */
export function hostsOf(m: AlertMute): string {
    if (m.host_id) return m.hostname || t("alerts:mute.deletedHost");
    return m.tag || t("alerts:mute.allHosts");
}

export const HostsOf = ({ mute: m }: { mute: AlertMute }) => (m.tag ? <Mono>{m.tag}</Mono> : hostsOf(m));

export function ruleOf(m: AlertMute): string {
    if (!m.rule_id) return t("alerts:mute.allRules");
    return m.rule_kind ? ruleName(m.rule_kind, m.rule_name ?? "", m.default_name) : t("alerts:mute.deletedRule");
}

export const whoMade = (t: T, m: AlertMute) => personName(t, m.created_by_name);

/** Who muted, and why if they said so. */
export const because = (t: T, m: AlertMute) =>
    m.reason ? t("alerts:mute.because", { who: whoMade(t, m), reason: m.reason }) : whoMade(t, m);
