import { useMemo } from "react";

import { type T, translated, useT } from "@/i18n";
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
const riskWord = (c: FileCap) => translated("security:severity", risk(c), risk(c));

const capColumns = (t: T): readonly CompleteColumn<FileCap>[] => [
    field("path", t("collected:fileCaps.binary"), { primary: true, mono: true, cut: true }),
    field("caps", t("collected:fileCaps.caps"), { mono: true, cut: true, phone: "below" }),
    field("risk", t("collected:fileCaps.risk"), {
        text: riskWord,
        filter: true,
        phone: "beside",
        cell: (c) => <Badge tone={severityTone(risk(c))}>{riskWord(c)}</Badge>,
    }),
    field("allowlisted", t("collected:fileCaps.known"), { filter: true, text: (c) => t(c.allowlisted ? "collected:fileCaps.allowlisted" : "collected:fileCaps.outlier") }),
];


// A host has some dozens. The plugin does not say when it leaves some out,
// so it must not: more than fit an answer is an error.
const NO_LIMIT = 1_000_000;

export function FileCaps(plugin: PluginUIProps) {
    const t = useT();
    const columns = useMemo(() => capColumns(t), [t]);
    return (
        <PluginTable<ListFileCapsResponse, FileCap>
            plugin={plugin}
            method="list_file_caps"
            id="file-caps"
            noun="binary"
            toggles={[{ id: "include_allowlisted", label: t("collected:fileCaps.includeAllowlisted") }]}
            request={(on) => ({ include_allowlisted: on.includes("include_allowlisted"), max_results: NO_LIMIT })}
            rowsFrom={(r) => r.entries}
            rowID={(c) => c.path ?? ""}
            columns={columns}
            search={t("collected:fileCaps.search")}
            empty={t("collected:fileCaps.none")}
        />
    );
}
