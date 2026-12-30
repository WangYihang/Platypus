import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { PackageCheck } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import GatedButton from "@/components/GatedButton";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { asDialog, lazyPart } from "@/components/lazyPart";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import { type HostAudit, type InventoryFinding, type PackageAuditItem, type PendingUpdates, packageAudit } from "@/lib/api";
import { systemOf } from "@/lib/hostSystem";
import { useHost } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import ItemSection, { showIn } from "../shared/ItemSection";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged, labelled } from "../shared/flags";
import InstalledFiles from "./InstalledFiles";
import {
    type KeyRow,
    REPOSITORY_FLAGS,
    type RepositoryRow,
    UPDATE_FLAGS,
    type UpdateRow,
    keyColumns,
    repositoryColumns,
    signedLabel,
    updateColumns,
    windowsUpdateColumns,
} from "./packageAuditColumns";
import { usePackageSummary } from "./usePackageSummary";
import { locale, t, type TextKey, translated, useT, withTexts } from "@/i18n";
import Trans from "@/i18n/Trans";

const FILTERS = ["flags"] as const;
const REPO_FILTERS = ["repo_flags"] as const;
const NONE = [] as const;
type HostProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// PackageAuditView is the stored inventory of how far behind the host's
// packages are, how old that answer is, and whom its package manager trusts
// (#451). Windows has the updates and no package manager (#590).
export default function PackageAuditView({ projectID, hostID, hostOS, active }: PluginUIProps) {
    const t = useT();
    const key = qk.hostPackageAudit(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => packageAudit.get(projectID, hostID), enabled: active });
    const summary = usePackageSummary({ projectID, hostID, active: active && !!query.data?.collected });
    const known = summary.data?.items.some((i) => i.updates?.total !== undefined);
    const updates = useTableState(FILTERS);
    // Searches of their own: ?q= is the updates'.
    const repositories = useTableState(REPO_FILTERS, undefined, "repo");
    const keys = useTableState(NONE, undefined, "key");
    const packages = systemOf(hostOS).packageRepositories;
    const columns = useMemo(
        () => ({ updates: packages ? updateColumns(t) : windowsUpdateColumns(t), repositories: repositoryColumns(t), keys: keyColumns(t) }),
        [t, packages],
    );
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what={t("system:packageAudit.these")} error={query.error} onRetry={query.refetch} />;
    }
    const host = { projectID, hostID, active };
    const items = { ...host, audit, api: packageAudit, queryKey: key };
    const more = (finding: InventoryFinding) => (
        <>
            <ShowFlagged finding={finding} labels={labelled(UPDATE_FLAGS)} noun="update" show={(flag) => showIn("updates", () => updates.setFilter("flags", [flag]))} />
            <ShowFlagged
                finding={finding}
                labels={labelled(REPOSITORY_FLAGS)}
                noun="repository"
                show={(flag) => showIn("repositories", () => repositories.setFilter("repo_flags", [flag]))}
            />
        </>
    );
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                {...host}
                kind="package_audit"
                audit={audit}
                query={query}
                queryKey={key}
                collect={() => packageAudit.refresh(projectID, hostID)}
                collected={(res) => t("system:shared.items", { count: res.items })}
            />
            {audit.collected ? (
                <>
                    <Summary {...host} packages={packages} />
                    <AuditFindings audit={audit} more={more} />
                    <ItemSection<UpdateRow>
                        {...items}
                        type="update"
                        id="updates"
                        title={t("system:packageAudit.updates.title")}
                        aside={
                            <span className="flex flex-wrap items-center gap-3">
                                {t(packages ? "system:packageAudit.updates.aside" : "system:packageAudit.windows.aside")}
                                <InstallUpdates {...host} />
                            </span>
                        }
                        none={t(known ? "system:packageAudit.updates.none" : "system:packageAudit.updates.notKnown")}
                        state={updates}
                        noun="update"
                        flags={updates.filters.flags}
                        columns={columns.updates}
                        rowID={({ update: u }) => `${u.name} ${u.arch} ${u.available}`}
                        search={t(packages ? "system:packageAudit.updates.search" : "system:packageAudit.windows.search")}
                    />
                    {packages && (
                        <>
                            <ItemSection<RepositoryRow>
                                {...items}
                                type="repository"
                                id="repositories"
                                title={t("system:packageAudit.repositories.title")}
                                aside={t("system:packageAudit.repositories.aside")}
                                none={t("system:packageAudit.repositories.none")}
                                state={repositories}
                                noun="repository"
                                flags={repositories.filters.repo_flags}
                                columns={columns.repositories}
                                rowID={({ repository: r }) => `${r.path}:${r.line} ${r.name}`}
                                search={t("system:packageAudit.repositories.search")}
                                detail={(row) => <RepositoryDetails row={row} />}
                            />
                            <ItemSection<KeyRow>
                                {...items}
                                type="key"
                                id="keys"
                                title={t("system:packageAudit.keys.title")}
                                aside={t("system:packageAudit.keys.aside")}
                                none={t("system:packageAudit.keys.none")}
                                state={keys}
                                noun="key"
                                columns={columns.keys}
                                rowID={({ key: k }) => `${k.path} ${k.fingerprint}`}
                                search={t("system:packageAudit.keys.search")}
                            />
                            <InstalledFiles {...host} listed={audit.types.changed_file ?? 0} />
                        </>
                    )}
                    <Coverage audit={audit} packages={packages} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<PackageCheck />}
                    title={t("system:packageAudit.notCollected")}
                    description={t(packages ? "system:packageAudit.hint" : "system:packageAudit.windows.hint")}
                />
            )}
        </div>
    );
}

const BulkUpdatesDialog = lazyPart(withTexts(() => import("@/pages/fleet/bulk/BulkUpdatesDialog"), "hosts", "plugins"), asDialog);

// The package managers that the server can install updates with.
const UPDATED_HERE = ["apt", "dnf"];

function InstallUpdates({ projectID, hostID, active }: HostProps) {
    const t = useT();
    const summary = usePackageSummary({ projectID, hostID, active });
    const manager = summary.data?.items.find((i) => i.updates)?.updates?.manager ?? "";
    const { can } = useAccess(projectID);
    const { data: host } = useHost(projectID, hostID);
    const [open, setOpen] = useState(false);
    if (!host || !can("hosts:exec") || !UPDATED_HERE.includes(manager)) return null;
    return (
        <>
            <GatedButton why={host.look_only ? t("common:lookOnly.updates") : ""} size="sm" variant="outline" onClick={() => setOpen(true)}>
                {t("hosts:bulk.updates.menu")}
            </GatedButton>
            {open && <BulkUpdatesDialog projectID={projectID} hosts={[host]} selector="" open onOpenChange={setOpen} />}
        </>
    );
}

const note = "text-xs text-text-secondary wrap-anywhere";

function State({ label, tone, children }: { label: string; tone: Tone; children?: React.ReactNode }) {
    return (
        <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <Badge dot tone={tone}>
                {label}
            </Badge>
            {children && <span className={`min-w-0 ${note}`}>{children}</span>}
        </div>
    );
}

const RESTART: Record<string, [TextKey, Tone]> = {
    needed: ["system:packageAudit.restart.needed", "warning"],
    not_needed: ["system:packageAudit.restart.notNeeded", "success"],
};
const AUTOMATIC: Record<string, [TextKey, Tone]> = {
    on: ["system:packageAudit.automatic.on", "success"],
    lists_only: ["system:packageAudit.automatic.listsOnly", "neutral"],
    off: ["system:packageAudit.automatic.off", "neutral"],
};
const NOT_KNOWN: [TextKey, Tone] = ["system:shared.notKnown", "neutral"];

function Summary({ packages, ...props }: HostProps & { packages: boolean }) {
    const t = useT();
    const { data, error, refetch } = usePackageSummary(props);
    if (!data) return <StateView state="loading" what={t("system:packageAudit.summary")} error={error} onRetry={refetch} />;
    const find = <K extends keyof PackageAuditItem>(key: K) => data.items.find((i) => i[key])?.[key];
    const restart = find("restart");
    const automatic = find("automatic_updates");
    const [restartLabel, restartTone] = RESTART[restart?.state ?? ""] ?? NOT_KNOWN;
    const [automaticLabel, automaticTone] = AUTOMATIC[automatic?.state ?? ""] ?? NOT_KNOWN;
    return (
        <Section title={t("system:packageAudit.title")} aside={t("system:shared.asOfLast")}>
            <DataList
                items={[
                    ...updateRows(find("updates"), data.items.flatMap((i) => i.patch ?? []), packages),
                    {
                        label: t("system:packageAudit.automatic.label"),
                        value: (
                            <State label={t(automaticLabel)} tone={automaticTone}>
                                {automatic?.settings.map((s) => `${s.name}: ${s.value}`).join(", ")}
                            </State>
                        ),
                    },
                    {
                        label: t("system:packageAudit.restart.label"),
                        value: (
                            <State label={t(restartLabel)} tone={restartTone}>
                                {restart && translated("system:packageAudit.restart.reason", restart.reason, restart.reason)}
                                {restart?.running && ` ${t("system:packageAudit.restart.running", { kernel: restart.running })}`}
                            </State>
                        ),
                    },
                ]}
            />
        </Section>
    );
}

// updateRows never shows a number that is not known as none.
function updateRows(u: PendingUpdates | undefined, patches: { name: string; severity?: string }[], packages: boolean) {
    const known = u?.total !== undefined;
    return [
        {
            label: t("system:packageAudit.securityUpdates"),
            value: <SecurityUpdates updates={u} />,
        },
        ...(patches.length
            ? [
                  {
                      label: t("system:packageAudit.securityPatches"),
                      value: (
                          <span className="font-mono text-xs wrap-anywhere">
                              {patchNames(patches)}
                          </span>
                      ),
                  },
              ]
            : []),
        {
            label: t("system:packageAudit.allUpdates"),
            value: known ? (
                <span>
                    {u.total}
                    {u.total! > u.listed && <span className={note}> · {t("system:shared.firstListed", { n: u.listed })}</span>}
                </span>
            ) : (
                <State label={t("system:shared.notKnown")} tone="neutral">
                    {u?.unknown}
                </State>
            ),
        },
        {
            label: t(packages ? "system:packageAudit.listsRefreshed" : "system:packageAudit.windows.searched"),
            value: (
                <When unix={u?.refreshed_unix}>
                    {u?.repository && <span className={note}> · {t("system:packageAudit.oldest", { repository: u.repository })}</span>}
                </When>
            ),
        },
        ...(packages ? [] : [{ label: t("system:packageAudit.windows.installed"), value: <When unix={u?.installed_unix} /> }]),
    ];
}

function When({ unix, children }: { unix?: number; children?: React.ReactNode }) {
    const t = useT();
    if (!unix) return t("system:shared.notKnown");
    const at = new Date(unix * 1000);
    return (
        <span title={at.toLocaleString(locale())}>
            {fromNow(at)}
            {children}
        </span>
    );
}

const MAX_PATCHES = 20;

function patchNames(patches: { name: string; severity?: string }[]) {
    const items = patches
        .slice(0, MAX_PATCHES)
        .map((p) => (p.severity ? `${p.name} (${p.severity})` : p.name))
        .join(", ");
    return patches.length > MAX_PATCHES ? t("system:packageAudit.andMore", { items }) : items;
}

function SecurityUpdates({ updates: u }: { updates?: PendingUpdates }) {
    const t = useT();
    if (u?.security_total === undefined) {
        return (
            <State label={t("system:shared.notKnown")} tone="neutral">
                {u?.security_reason ?? u?.unknown}
            </State>
        );
    }
    const n = u.security_total;
    const left = u.not_marked ?? 0;
    // None that is marked is not none.
    const tone = n > 0 ? "warning" : left > 0 ? "neutral" : "success";
    return (
        <State
            label={
                n > 0 ? t("system:packageAudit.pending", { n }) : t(left > 0 ? "system:packageAudit.noneMarked" : "system:shared.none")
            }
            tone={tone}
        >
            {left > 0 && t("system:packageAudit.notMarked", { n: left })}
        </State>
    );
}

function RepositoryDetails({ row: { repository: r } }: { row: RepositoryRow }) {
    const t = useT();
    const left = r.urls_total - (r.urls?.length ?? 0);
    const urls = r.urls?.join(", ") || t("system:shared.none");
    return (
        <DataList
            items={[
                {
                    label: t("system:columns.file"),
                    value: (
                        <FileLink path={r.path}>
                            {r.path}:{r.line}
                        </FileLink>
                    ),
                },
                {
                    label: t("system:packageAudit.details.addresses"),
                    value: (
                        <span className="font-mono wrap-anywhere">
                            {left > 0 ? t("system:shared.andMore", { items: urls, n: left }) : urls}
                        </span>
                    ),
                },
                { label: t("system:columns.signature"), value: r.setting ? `${signedLabel(r)}: ${r.setting}` : signedLabel(r) },
                { label: t("system:packageAudit.details.keys"), value: <span className="font-mono wrap-anywhere">{r.keys?.join(", ") || t("system:packageAudit.details.anyKey")}</span> },
                { label: t("system:packageAudit.details.login"), value: t(r.login ? "system:packageAudit.details.needsLogin" : "system:shared.none") },
            ]}
        />
    );
}

const COUNTS: Record<string, TextKey> = { repositories_not_listed: "system:packageAudit.notListed" };

function Coverage({ audit, packages }: { audit: HostAudit; packages: boolean }) {
    return (
        <AuditCoverage
            audit={audit}
            counts={COUNTS}
            of="thing"
        >
            <Trans
                k={packages ? "system:packageAudit.coverage" : "system:packageAudit.windows.coverage"}
                parts={{ packages: <Link to="../packages" relative="path" className={linkClass} /> }}
            />
        </AuditCoverage>
    );
}
