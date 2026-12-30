import CheckboxLabel from "@/components/CheckboxLabel";
import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import OptionSelect from "@/components/OptionSelect";
import { type EnvMatch, type EnvSearchOpts, envSearchParams, searchProjectEnvironment } from "@/lib/api";
import { nameOf } from "@/lib/nouns";

import SearchPanel, { HostField, SearchField } from "./SearchPanel";
import { type T, useT } from "@/i18n";

const PAGE_ROWS = 500;

const BLANK = { name: "", value: "", exact: false, source: "", hosts: [] as readonly string[] };
type Draft = typeof BLANK;

const toOpts = (d: Draft): EnvSearchOpts => ({ ...d, source: d.source as EnvSearchOpts["source"], limit: PAGE_ROWS });

const columns = (t: T): ServerColumn<EnvMatch>[] => [
    { id: "name", header: t("inventory:column.name"), phone: "below", className: "whitespace-normal wrap-anywhere", cell: (m) => <Mono>{m.name}</Mono> },
    {
        id: "value",
        header: t("inventory:column.value"),
        phone: "below",
        className: "min-w-60 whitespace-normal wrap-anywhere text-text-secondary",
        cell: (m) => <Mono>{m.value}</Mono>,
    },
    {
        id: "source",
        header: t("inventory:column.source"),
        phone: "left",
        className: "whitespace-normal text-text-secondary",
        cell: (m) => (m.source === "file" ? m.path : `${m.process || nameOf(t, "process", 1)} (pid ${m.pid ?? "?"})`),
    },
    { id: "user", header: t("inventory:column.user"), phone: "right", className: "text-text-secondary", cell: (m) => m.user },
];

// EnvSearch finds environment variables of processes and env files.
export default function EnvSearch() {
    const t = useT();
    return (
        <SearchPanel
            id="env-matches"
            noun="variable"
            kind="environment"
            view="environment"
            blank={BLANK}
            fields={(d, change, choose) => (
                <>
                    <SearchField label={t("inventory:search.variable")} className="w-48" value={d.name} onChange={(name) => change({ name })} />
                    <SearchField label={t("inventory:column.value")} className="w-48" value={d.value} onChange={(value) => change({ value })} />
                    <CheckboxLabel checked={d.exact} onChange={(exact) => change({ exact })}>
                        {t("inventory:search.exact")}
                    </CheckboxLabel>
                    <OptionSelect
                        aria-label={t("inventory:column.source")}
                        size="sm"
                        value={d.source}
                        onChange={(source) => choose({ source })}
                        options={[
                            { value: "", label: t("inventory:search.anySource") },
                            { value: "process", label: t("inventory:search.processes") },
                            { value: "file", label: t("inventory:search.envFiles") },
                        ]}
                    />
                    <HostField value={d.hosts} onChange={(hosts) => choose({ hosts })} />
                </>
            )}
            search={(projectID, d, cursor) => searchProjectEnvironment(projectID, { ...toOpts(d), cursor })}
            columns={columns}
            rowID={(m) => [m.host_id, m.source, m.pid ?? m.path, m.name].join(" ")}
            export={{ kind: "env", params: (d) => envSearchParams(toOpts(d)) }}
        />
    );
}
