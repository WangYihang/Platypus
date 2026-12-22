import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import { severityTone } from "@/lib/severity";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

interface FileCap {
    path?: string;
    caps?: string;
    allowlisted?: boolean;
    risk?: string;
}

interface ListFileCapsResponse extends PluginAnswer {
    entries?: FileCap[];
}

const risk = (c: FileCap) => c.risk ?? "low";

const COLUMNS: readonly CompleteColumn<FileCap>[] = [
    field("path", "Binary", { primary: true, mono: true, cut: true }),
    field("caps", "Capabilities", { mono: true, cut: true, phone: "below" }),
    field("risk", "Risk", {
        text: risk,
        filter: true,
        phone: "beside",
        cell: (c) => <Badge tone={severityTone(risk(c))}>{risk(c)}</Badge>,
    }),
    field("allowlisted", "Known", { filter: true, text: (c) => (c.allowlisted ? "Allowlisted" : "Outlier") }),
];

const TOGGLES = [{ id: "include_allowlisted", label: "Include allowlisted (ping, mtr, …)" }];

// A host has some dozens. The plugin does not say when it leaves some out,
// so it must not: more than fit an answer is an error.
const NO_LIMIT = 1_000_000;

export function FileCaps(plugin: PluginUIProps) {
    return (
        <PluginTable<ListFileCapsResponse, FileCap>
            plugin={plugin}
            method="list_file_caps"
            id="file-caps"
            noun="binary"
            toggles={TOGGLES}
            request={(on) => ({ include_allowlisted: on.includes("include_allowlisted"), max_results: NO_LIMIT })}
            rowsFrom={(r) => r.entries}
            rowID={(c) => c.path ?? ""}
            columns={COLUMNS}
            search="Search path or capability"
            empty="No binary with capabilities out of the ordinary"
        />
    );
}
