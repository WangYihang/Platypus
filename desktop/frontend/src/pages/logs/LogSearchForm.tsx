import { type FormEvent, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import dayjs from "dayjs";
import { Search as SearchIcon, Square } from "lucide-react";
import { useSearchParams } from "react-router-dom";

import { FilterMenu } from "@/components/DataTableToolbar";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import TimeInput from "@/components/TimeInput";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type Host, type LogSearch, MAX_LOG_SEARCH_HOSTS, getHost, listMatchingHosts } from "@/lib/api";
import { DECIDED, useHostFilter, useHostFilters } from "@/lib/queries/hosts";
import { useT } from "@/i18n";

import type { Search } from "./useLogSearch";

const HOURS = { "0.25": "quarter", "1": "hour", "6": "hours6", "24": "day", "168": "week" } as const;
const WEEK = 168;

const EXAMPLES: Record<LogSearch["source"], string> = {
    journal: "nginx.service",
    file: "/var/log/nginx/error.log",
    container: "shop-api",
};

const SOURCES = ["journal", "file", "container"] as const;

const CHOSEN = "chosen";

interface Props {
    projectID: string;
    running: boolean;
    start: (asked: Search["asked"], hosts: readonly Host[]) => Promise<void>;
    stop: () => void;
}

// LogSearchForm asks what to look for, on which hosts, when and where.
export default function LogSearchForm({ projectID, running, start, stop }: Props) {
    const t = useT();
    // The last search is in the address, for a reload.
    const [params, setParams] = useSearchParams();
    const [chosen, setChosen] = useState<readonly string[]>(() => params.getAll("host"));
    // "" is all hosts, tag:… those with a tag.
    const [which, setWhich] = useState(chosen.length > 0 ? CHOSEN : (params.get("on") ?? ""));
    const [text, setText] = useState(params.get("text") ?? "");
    const [source, setSource] = useState(() => SOURCES.find((s) => s === params.get("source")) ?? "journal");
    const [name, setName] = useState(params.get("name") ?? "");
    const [opened] = useState(Date.now);
    const [asked] = useState(() => [Number(params.get("from")), Number(params.get("until"))] as const);
    const [hours, setHours] = useState(() => (asked[0] && asked[1] ? "" : Object.keys(HOURS).find((h) => h === params.get("hours")) ?? "1"));
    const [between, setBetween] = useState(hours ? ([opened - 3_600_000, opened] as const) : asked);
    const { data: values } = useHostFilters(projectID);
    const picker = useHostFilter(projectID, chosen, { several: true });

    const begin = useMutation({
        // The list is asked for now: it may have changed since the page opened.
        mutationFn: async () => {
            const tag = which.startsWith("tag:") ? [which.slice(4)] : [];
            const hosts = which === CHOSEN
                ? await Promise.all(chosen.map((id) => getHost(projectID, id)))
                : await listMatchingHosts(projectID, { tag, status: DECIDED.filter((s) => s !== "rejected") });
            const some = hosts.filter((h) => h.agent_id);
            if (some.length === 0) throw new Error(t("logSearch:form.noHosts"));
            if (some.length > MAX_LOG_SEARCH_HOSTS) throw new Error(t("logSearch:form.tooMany", { n: some.length, max: MAX_LOG_SEARCH_HOSTS }));
            const [since, until] = hours ? [Date.now() - Number(hours) * 3_600_000, Date.now()] : between;
            void start(
                { text, source, name: name.trim(), since: new Date(since).toISOString(), until: new Date(until).toISOString(), selector: which === CHOSEN ? "" : which },
                some,
            );
        },
    });
    function submit(e: FormEvent) {
        e.preventDefault();
        setParams(
            [
                ...(which === CHOSEN ? chosen.map((id) => ["host", id]) : [["on", which]]),
                ["text", text], ["source", source], ["name", name.trim()],
                ...(hours ? [["hours", hours]] : [["from", `${between[0]}`], ["until", `${between[1]}`]]),
            ].filter(([, value]) => value) as [string, string][],
            { replace: true },
        );
        begin.mutate();
    }

    return (
        <form className="grid gap-3" role="search" aria-label={t("logSearch:form.title")} onSubmit={submit}>
            <div className="grid items-start gap-3 sm:grid-cols-2 lg:grid-cols-[minmax(0,2fr)_minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1.4fr)]">
                <Field label={t("logSearch:form.text")} hint={t("logSearch:form.kept")}>
                    <Input value={text} onChange={(e) => setText(e.target.value)} required maxLength={256} className="font-mono" autoFocus />
                </Field>
                <Field label={t("logSearch:form.hosts")}>
                    <OptionSelect
                        className="w-full"
                        value={which}
                        onChange={setWhich}
                        options={[
                            { value: "", label: t("logSearch:form.allHosts") },
                            { value: CHOSEN, label: t("logSearch:form.chosen", { count: chosen.length }) },
                            ...(values?.tag ?? []).map((v) => ({ value: `tag:${v.value}`, label: t("logSearch:form.tag", { tag: v.value, count: v.count }) })),
                        ]}
                    />
                </Field>
                <Field label={t("logSearch:form.time")}>
                    <OptionSelect
                        className="w-full"
                        value={hours}
                        onChange={setHours}
                        options={[
                            ...Object.entries(HOURS).sort(([a], [b]) => Number(a) - Number(b)).map(([value, key]) => ({ value, label: t(`logSearch:form.last.${key}`) })),
                            { value: "", label: t("logSearch:form.between") },
                        ]}
                    />
                </Field>
                <Field label={t("logSearch:form.source")}>
                    <OptionSelect
                        className="w-full"
                        value={source}
                        onChange={(v) => {
                            setSource(v as LogSearch["source"]);
                            setName("");
                        }}
                        options={SOURCES.map((value) => ({ value, label: t(`logSearch:form.sources.${value}`) }))}
                    />
                </Field>
            </div>
            {!hours && (
                <div className="flex flex-wrap items-center gap-2 text-sm">
                    <TimeInput label={t("logSearch:form.from")} value={between[0]} min={dayjs(opened).subtract(1, "year").valueOf()} max={between[1]} onChange={(ms) => setBetween([ms, between[1]])} />
                    <span aria-hidden>–</span>
                    <TimeInput label={t("logSearch:form.until")} value={between[1]} min={between[0]} max={dayjs(between[0]).add(WEEK, "hour").valueOf()} onChange={(ms) => setBetween([between[0], ms])} />
                </div>
            )}
            <div className="flex flex-wrap items-end gap-3">
                <div className="min-w-0 grow basis-60 sm:max-w-sm">
                    <Field label={t(`logSearch:form.names.${source}`)}>
                        <Input
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            required={source !== "journal"}
                            placeholder={EXAMPLES[source]}
                            className="font-mono"
                        />
                    </Field>
                </div>
                {which === CHOSEN && (
                    <FilterMenu filter={{ ...picker, id: "host", label: t("logSearch:form.choose"), text: t("common:host.find") }} on={chosen} set={setChosen} />
                )}
                {running ? (
                    <Button type="button" variant="outline" onClick={stop}><Square />{t("logSearch:form.stop")}</Button>
                ) : (
                    <Button type="submit" loading={begin.isPending}><SearchIcon />{t("logSearch:form.search")}</Button>
                )}
            </div>
            <p className="text-xs text-text-muted">{t("logSearch:form.how")}</p>
            {begin.error && <InlineError error={begin.error} />}
        </form>
    );
}
