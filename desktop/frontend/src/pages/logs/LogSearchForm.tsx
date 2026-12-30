import { type FormEvent, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import dayjs from "dayjs";
import { Search as SearchIcon, Square } from "lucide-react";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";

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

const CHOSEN = "chosen";

/** What the form was sent with. */
interface Sent {
    chosen: readonly string[];
    which: string;
    text: string;
    source: LogSearch["source"];
    name: string;
    hours: string;
    between: readonly [number, number];
}

/** What the form starts with. The last search is there for a reload: not in the address, as
 *  its text would get into logs of proxies. */
function startOf(state: unknown, hosts: readonly string[], now: number): Sent {
    return (state as { sent?: Sent } | null)?.sent ?? {
        chosen: hosts,
        which: hosts.length > 0 ? CHOSEN : "",
        text: "",
        source: "journal",
        name: "",
        hours: "1",
        between: [now - 3_600_000, now],
    };
}

interface Props {
    projectID: string;
    running: boolean;
    start: (asked: Search["asked"], hosts: readonly Host[], lookOnly: number) => Promise<void>;
    stop: () => void;
}

// LogSearchForm asks what to look for, on which hosts, when and where.
export default function LogSearchForm({ projectID, running, start, stop }: Props) {
    const t = useT();
    const [params] = useSearchParams();
    const navigate = useNavigate();
    const at = useLocation();
    const [opened] = useState(Date.now);
    const [first] = useState(() => startOf(at.state, params.getAll("host"), opened));
    const [chosen, setChosen] = useState(first.chosen);
    // "" is all hosts, tag:… those with a tag.
    const [which, setWhich] = useState(first.which);
    const [text, setText] = useState(first.text);
    const [source, setSource] = useState(first.source);
    const [name, setName] = useState(first.name);
    const [hours, setHours] = useState(first.hours);
    const [between, setBetween] = useState(first.between);
    const { data: values } = useHostFilters(projectID);
    const picker = useHostFilter(projectID, chosen, { several: true });

    const begin = useMutation({
        // The list is asked for now: it may have changed since the page opened.
        mutationFn: async () => {
            const tag = which.startsWith("tag:") ? [which.slice(4)] : [];
            const hosts = which === CHOSEN
                ? await Promise.all(chosen.map((id) => getHost(projectID, id)))
                : await listMatchingHosts(projectID, { tag, status: DECIDED.filter((s) => s !== "rejected") });
            const withAgent = hosts.filter((h) => h.agent_id);
            const some = withAgent.filter((h) => !h.look_only);
            const lookOnly = withAgent.length - some.length;
            if (some.length === 0 && lookOnly > 0) throw new Error(t("logSearch:form.onlyLookOnly"));
            if (some.length === 0) throw new Error(t("logSearch:form.noHosts"));
            if (some.length > MAX_LOG_SEARCH_HOSTS) throw new Error(t("logSearch:form.tooMany", { n: some.length, max: MAX_LOG_SEARCH_HOSTS }));
            const [since, until] = hours ? [Date.now() - Number(hours) * 3_600_000, Date.now()] : between;
            void start(
                { text, source, name: name.trim(), since: new Date(since).toISOString(), until: new Date(until).toISOString(), selector: which === CHOSEN ? "" : which },
                some,
                lookOnly,
            );
        },
    });
    function submit(e: FormEvent) {
        e.preventDefault();
        const sent: Sent = { chosen, which, text, source, name, hours, between };
        void navigate(at, { replace: true, state: { sent } });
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
                        options={(["journal", "file", "container"] as const).map((value) => ({ value, label: t(`logSearch:form.sources.${value}`) }))}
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
