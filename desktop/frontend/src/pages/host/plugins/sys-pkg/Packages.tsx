// Packages tab — sys-pkg-{linux,darwin,windows}. Two RPCs:
//   list_installed → table with search + max_results form
//   list_upgradable → table of pending updates
//
// The component renders a top-level toggle to swap between them.
// Per-OS variants share schema; the Linux backend auto-detects
// apt/dnf/yum/zypper/pacman and reports its choice in the
// `backend` field, which we surface in the empty-state text.

import { useState } from "react";

import RPCTable, { type Column } from "../shared/RPCTable";
import { space } from "../../../../layout/theme";
import type { PluginUIProps } from "../registry";
import ViewTabs from "@/components/ViewTabs";

interface Package {
    name: string;
    version: string;
    arch?: string;
}

interface ListInstalledResponse {
    packages?: Package[];
    backend?: string;
    truncatedAt?: number;
    error?: string;
}

interface Update {
    name: string;
    currentVersion?: string;
    availableVersion: string;
}

interface ListUpgradableResponse {
    updates?: Update[];
    backend?: string;
    error?: string;
}

const INSTALLED_COLUMNS: ReadonlyArray<Column<Package>> = [
    { field: "name", label: "Package", primary: true, mono: true },
    { field: "version", label: "Version", mono: true },
    {
        field: "arch",
        label: "Arch",
        mono: true,
        render: (row) => row.arch ?? "—",
    },
];

const UPDATE_COLUMNS: ReadonlyArray<Column<Update>> = [
    { field: "name", label: "Package", primary: true, mono: true },
    {
        field: "currentVersion",
        label: "Installed",
        mono: true,
        render: (row) => row.currentVersion ?? "—",
    },
    { field: "availableVersion", label: "Available", mono: true },
];

type View = "installed" | "upgradable";

export function Packages({
    pluginID,
    projectID,
    agentID,
    active,
}: PluginUIProps & { pluginID: string }) {
    const [view, setView] = useState<View>("installed");

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "installed", label: "Installed" },
                    { value: "upgradable", label: "Upgradable" },
                ]}
            />

            {view === "installed" ? (
                <RPCTable<ListInstalledResponse, Package>
                    projectID={projectID}
                    agentID={agentID}
                    pluginID={pluginID}
                    method="list_installed"
                    active={active}
                    requestForm={[
                        {
                            field: "query",
                            kind: "search",
                            label: "Search",
                            default: "",
                            debounceMs: 300,
                            placeholder: "openssl",
                        },
                        {
                            field: "max_results",
                            kind: "number",
                            label: "Max",
                            default: 500,
                            min: 10,
                            max: 5000,
                            step: 100,
                        },
                    ]}
                    buildRequest={(form) => ({
                        ...(form.query ? { query: form.query } : {}),
                        max_results: Number(form.max_results) || 500,
                    })}
                    rowsFrom={(r) => r.packages ?? []}
                    rowKey={(p) => p.name}
                    columns={INSTALLED_COLUMNS}
                    refreshMs={0}
                    emptyText="No matching packages."
                />
            ) : (
                <RPCTable<ListUpgradableResponse, Update>
                    projectID={projectID}
                    agentID={agentID}
                    pluginID={pluginID}
                    method="list_upgradable"
                    active={active}
                    rowsFrom={(r) => r.updates ?? []}
                    rowKey={(u) => u.name}
                    columns={UPDATE_COLUMNS}
                    refreshMs={0}
                    emptyText="Nothing to upgrade."
                />
            )}
        </div>
    );
}
