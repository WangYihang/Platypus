import { useId, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { FilterMenu } from "@/components/DataTableToolbar";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { Input } from "@/components/ui/input";
import { createAlertMute } from "@/lib/api";
import { useAlertRules } from "@/lib/queries/alerts";
import { useHostFilter, useHostFilters } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { ruleName } from "@/lib/sentence";
import { useT } from "@/i18n";

import Choices from "@/components/Choices";
import TimeInput from "@/components/TimeInput";
import { at, span } from "./words";
import { endOf, type Length, LengthField, lengthLabel, MOST, nextHour } from "./times";

type Hosts = "one" | "tag" | "all";

interface Props {
    projectID: string;
    /** What it is opened for; both can still be changed. */
    hostID?: string;
    ruleID?: string;
    onClose: () => void;
}

// MuteDialog holds back the messages about some alerts for a while.
export default function MuteDialog({ projectID, hostID = "", ruleID = "", onClose }: Props) {
    const t = useT();
    const client = useQueryClient();
    const [hosts, setHosts] = useState<Hosts>(ruleID && !hostID ? "all" : "one");
    const [host, setHost] = useState(hostID);
    const [tag, setTag] = useState("");
    const [rule, setRule] = useState(ruleID);
    // Undefined is now.
    const [start, setStart] = useState<number>();
    const [length, setLength] = useState<Length>({ hours: "2", at: 0 });
    const [reason, setReason] = useState("");
    const [opened] = useState(Date.now);
    const from = start ?? opened;

    async function save() {
        const mute = await createAlertMute(projectID, {
            ...(hosts === "one" && { host_id: host }),
            ...(hosts === "tag" && { tag: tag.trim() }),
            ...(rule && { rule_id: rule }),
            ...(start && { starts_at_ms: start }),
            ends_at_ms: endOf(length, start ?? Date.now()),
            ...(reason.trim() && { reason: reason.trim() }),
        });
        const ends = at(mute.ends_at_ms);
        toast.success(start ? t("alerts:mute.planned", span(mute.starts_at_ms, mute.ends_at_ms)) : t("alerts:mute.done", { time: ends }));
        await client.invalidateQueries({ queryKey: qk.alerts(projectID) });
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("alerts:mute.add")}
            description={t("alerts:mute.addNote")}
            submitLabel={length.hours === "at" ? t("alerts:mute.do") : t("alerts:mute.doFor", { length: lengthLabel(length.hours) })}
            submitDisabled={(hosts === "one" && !host) || (hosts === "tag" && !tag.trim())}
            onSubmit={save}
            data-testid="mute-dialog"
        >
            <Choices
                label={t("alerts:mute.hosts")}
                value={hosts}
                onChange={setHosts}
                options={[
                    { value: "one", label: t("alerts:mute.oneHost") },
                    { value: "tag", label: t("alerts:mute.tagged") },
                    { value: "all", label: t("alerts:mute.allHosts") },
                ]}
                hint={hosts === "tag" && t("alerts:mute.tagHint")}
            >
                {hosts === "one" && <HostPicker projectID={projectID} host={host} onChange={setHost} />}
                {hosts === "tag" && <TagInput projectID={projectID} tag={tag} onChange={setTag} />}
            </Choices>
            <RuleField projectID={projectID} rule={rule} onChange={setRule} />
            <Choices
                label={t("alerts:mute.starts")}
                value={start ? "at" : "now"}
                onChange={(v) => setStart(v === "at" ? nextHour() : undefined)}
                options={[
                    { value: "now", label: t("alerts:mute.now") },
                    { value: "at", label: t("alerts:mute.chooseTime") },
                ]}
            >
                {start && <TimeInput label={t("alerts:mute.startAt")} value={start} min={opened} max={opened + MOST} onChange={setStart} />}
            </Choices>
            <LengthField
                value={length}
                from={from}
                max={from + MOST}
                hint={t("alerts:mute.span", span(from, endOf(length, from)))}
                onChange={setLength}
            />
            <Field label={t("alerts:mute.reason")}>
                <Input value={reason} maxLength={500} onChange={(e) => setReason(e.target.value)} />
            </Field>
        </FormDialog>
    );
}

// HostPicker finds the host by its name, as the filters of the lists do.
function HostPicker({ projectID, host, onChange }: { projectID: string; host: string; onChange: (id: string) => void }) {
    const t = useT();
    const on = host ? [host] : [];
    const picker = useHostFilter(projectID, on);
    return (
        <div>
            <FilterMenu
                // A new one closes the list when a host is chosen.
                key={host}
                filter={{ ...picker, id: "host", label: String(picker.options?.[0]?.label ?? t("alerts:mute.chooseHost")), text: t("alerts:mute.findHost") }}
                on={on}
                set={([id = ""]) => onChange(id)}
            />
        </div>
    );
}

function TagInput({ projectID, tag, onChange }: { projectID: string; tag: string; onChange: (tag: string) => void }) {
    const t = useT();
    const list = useId();
    const { data } = useHostFilters(projectID);
    return (
        <>
            {/* i18n-ignore: a tag */}
            <Input list={list} aria-label={t("alerts:mute.tag")} className="font-mono" placeholder="env=prod" value={tag} onChange={(e) => onChange(e.target.value)} />
            <datalist id={list}>{data?.tag.map(({ value }) => <option key={value} value={value} />)}</datalist>
        </>
    );
}

function RuleField({ projectID, rule, onChange }: { projectID: string; rule: string; onChange: (id: string) => void }) {
    const t = useT();
    const { data } = useAlertRules(projectID);
    const rules = (data?.rules ?? []).map((r) => ({ value: r.id, label: ruleName(r.kind, r.name, r.default_name) }));
    return (
        <Field
            label={t("alerts:mute.rule")}
            hint={!rule && t("alerts:mute.allRulesHint", { rule: t("alerts:kind.login_after_failures") })}
        >
            <OptionSelect
                aria-label={t("alerts:mute.rule")}
                value={rule}
                onChange={onChange}
                options={[{ value: "", label: t("alerts:mute.allRules") }, ...rules]}
            />
        </Field>
    );
}
