import { useMemo, useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import { systemOf } from "@/lib/hostSystem";
import PluginTable, { MAX_ROWS, type PluginAnswer } from "../shared/PluginTable";
import ListAge from "../sys-pkg-audit/ListAge";
import { type T, useT } from "@/i18n";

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

const installedColumns = (t: T): readonly CompleteColumn<Package>[] => [
    field("name", t("system:columns.package"), { primary: true, mono: true }),
    field("version", t("system:packages.version"), { mono: true, phone: "left" }),
    field("arch", t("system:packages.architecture"), { mono: true, filter: true, phone: "right" }),
];

const updateColumns = (t: T): readonly CompleteColumn<Update>[] => [
    field("name", t("system:columns.package"), { primary: true, mono: true }),
    field("currentVersion", t("system:packages.installedVersion"), { mono: true, phone: "left" }),
    field("availableVersion", t("system:packages.availableVersion"), { mono: true, phone: "right" }),
];

const BY_NAME = { id: "name", desc: false };
const ALL = () => ({ max_results: MAX_ROWS });

type View = "installed" | "upgradable";

export function Packages(plugin: PluginUIProps) {
    const t = useT();
    const columns = useMemo(() => ({ installed: installedColumns(t), updates: updateColumns(t) }), [t]);
    const [view, setView] = useState<View>("installed");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "installed", label: t("system:packages.installed") },
                    { value: "upgradable", label: t("system:packages.upgradable") },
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
                    columns={columns.installed}
                    defaultSort={BY_NAME}
                    search={t("system:packages.search")}
                    empty={t("system:packages.none")}
                />
            ) : (
                <PluginTable<ListUpgradableResponse, Update>
                    plugin={plugin}
                    method="list_upgradable"
                    id="package-updates"
                    noun="update"
                    aside={systemOf(plugin.hostOS).linux && <ListAge {...plugin} />}
                    rowsFrom={(r) => r.updates}
                    rowID={(u) => `${u.name} ${u.currentVersion}`}
                    columns={columns.updates}
                    defaultSort={BY_NAME}
                    search={t("system:packages.search")}
                    empty={t("system:packages.noUpdates")}
                />
            )}
        </div>
    );
}
