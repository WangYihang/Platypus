import { useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { MAX_ROWS, type PluginAnswer } from "../shared/PluginTable";
import ListAge from "../sys-pkg-audit/ListAge";

interface Package {
    name: string;
    version: string;
    arch?: string;
}

interface ListInstalledResponse extends PluginAnswer {
    packages?: Package[];
    /** How many there are when some were left out. */
    truncated_at?: number;
}

interface Update {
    name: string;
    currentVersion?: string;
    availableVersion: string;
}

interface ListUpgradableResponse extends PluginAnswer {
    updates?: Update[];
}

const INSTALLED: readonly CompleteColumn<Package>[] = [
    field("name", "Package", { primary: true, mono: true }),
    field("version", "Version", { mono: true, phone: "left" }),
    field("arch", "Architecture", { mono: true, filter: true, phone: "right" }),
];

const UPDATES: readonly CompleteColumn<Update>[] = [
    field("name", "Package", { primary: true, mono: true }),
    field("currentVersion", "Installed", { mono: true, phone: "left" }),
    field("availableVersion", "Available", { mono: true, phone: "right" }),
];

const BY_NAME = { id: "name", desc: false };
const ALL = () => ({ max_results: MAX_ROWS });

type View = "installed" | "upgradable";

export function Packages(plugin: PluginUIProps) {
    const [view, setView] = useState<View>("installed");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "installed", label: "Installed" },
                    { value: "upgradable", label: "Upgradable" },
                ]}
            />
            {view === "installed" ? (
                <PluginTable<ListInstalledResponse, Package>
                    plugin={plugin}
                    method="list_installed"
                    id="packages"
                    noun="package"
                    request={ALL}
                    cutFrom={(r) => r.truncated_at || undefined}
                    hostSearch="query"
                    rowsFrom={(r) => r.packages}
                    // Several versions or architectures of one may be there.
                    rowID={(p) => `${p.name} ${p.version} ${p.arch}`}
                    columns={INSTALLED}
                    defaultSort={BY_NAME}
                    search="Search name or version"
                    empty="No packages"
                />
            ) : (
                <PluginTable<ListUpgradableResponse, Update>
                    plugin={plugin}
                    method="list_upgradable"
                    id="package-updates"
                    noun="update"
                    aside={plugin.hostOS === "linux" && <ListAge {...plugin} />}
                    rowsFrom={(r) => r.updates}
                    rowID={(u) => `${u.name} ${u.currentVersion}`}
                    columns={UPDATES}
                    defaultSort={BY_NAME}
                    search="Search name or version"
                    empty="Nothing to upgrade"
                />
            )}
        </div>
    );
}
