import CheckboxLabel from "@/components/CheckboxLabel";
import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import OptionSelect from "@/components/OptionSelect";
import { type EnvMatch, type EnvSearchOpts, envSearchParams, searchProjectEnvironment } from "@/lib/api";

import SearchPanel, { HostField, SearchField } from "./SearchPanel";

const PAGE_ROWS = 500;

const BLANK = { name: "", value: "", exact: false, source: "", hosts: [] as readonly string[] };
type Draft = typeof BLANK;

const toOpts = (d: Draft): EnvSearchOpts => ({ ...d, source: d.source as EnvSearchOpts["source"], limit: PAGE_ROWS });

const COLUMNS: ServerColumn<EnvMatch>[] = [
    { id: "name", header: "Name", phone: "below", className: "whitespace-normal wrap-anywhere", cell: (m) => <Mono>{m.name}</Mono> },
    {
        id: "value",
        header: "Value",
        phone: "below",
        className: "min-w-60 whitespace-normal wrap-anywhere text-text-secondary",
        cell: (m) => <Mono>{m.value}</Mono>,
    },
    {
        id: "source",
        header: "Source",
        phone: "left",
        className: "whitespace-normal text-text-secondary",
        cell: (m) => (m.source === "file" ? m.path : `${m.process || "process"} (pid ${m.pid ?? "?"})`),
    },
    { id: "user", header: "User", phone: "right", className: "text-text-secondary", cell: (m) => m.user },
];

// EnvSearch finds environment variables of processes and env files.
export default function EnvSearch() {
    return (
        <SearchPanel
            id="env-matches"
            noun="variable"
            view="environment"
            blank={BLANK}
            fields={(d, change, choose) => (
                <>
                    <SearchField label="Variable name" className="w-48" value={d.name} onChange={(name) => change({ name })} />
                    <SearchField label="Value" className="w-48" value={d.value} onChange={(value) => change({ value })} />
                    <CheckboxLabel checked={d.exact} onChange={(exact) => change({ exact })}>
                        Exact
                    </CheckboxLabel>
                    <OptionSelect
                        aria-label="Source"
                        size="sm"
                        value={d.source}
                        onChange={(source) => choose({ source })}
                        options={[
                            { value: "", label: "Any source" },
                            { value: "process", label: "Processes" },
                            { value: "file", label: "Env files" },
                        ]}
                    />
                    <HostField value={d.hosts} onChange={(hosts) => choose({ hosts })} />
                </>
            )}
            search={(projectID, d, cursor) => searchProjectEnvironment(projectID, { ...toOpts(d), cursor })}
            columns={COLUMNS}
            rowID={(m) => [m.host_id, m.source, m.pid ?? m.path, m.name].join(" ")}
            export={{ kind: "env", params: (d) => envSearchParams(toOpts(d)) }}
        />
    );
}
