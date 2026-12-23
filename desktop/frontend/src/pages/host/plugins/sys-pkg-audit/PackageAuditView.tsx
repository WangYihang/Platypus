import { useQuery } from "@tanstack/react-query";
import { PackageCheck } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import { type HostAudit, type InventoryFinding, type PackageAuditItem, type PendingUpdates, packageAudit } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import ItemSection, { showIn } from "../shared/ItemSection";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged } from "../shared/flags";
import InstalledFiles from "./InstalledFiles";
import {
    KEY_COLUMNS,
    type KeyRow,
    REPOSITORY_COLUMNS,
    REPOSITORY_FLAGS,
    type RepositoryRow,
    UPDATE_COLUMNS,
    UPDATE_FLAGS,
    type UpdateRow,
    signedLabel,
} from "./packageAuditColumns";
import { usePackageSummary } from "./usePackageSummary";
import { type TextKey, useT } from "@/i18n";

const FILTERS = ["flags"] as const;
const REPO_FILTERS = ["repo_flags"] as const;
const NONE = [] as const;
type HostProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// PackageAuditView is the stored inventory of how far behind the host's
// packages are, how old that answer is, and whom its package manager trusts
// (#451).
export default function PackageAuditView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const key = qk.hostPackageAudit(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => packageAudit.get(projectID, hostID), enabled: active });
    const updates = useTableState(FILTERS);
    // Searches of their own: ?q= is the updates'.
    const repositories = useTableState(REPO_FILTERS, undefined, "repo");
    const keys = useTableState(NONE, undefined, "key");
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what="the updates" error={query.error} onRetry={query.refetch} />;
    }
    const host = { projectID, hostID, active };
    const items = { ...host, audit, api: packageAudit, queryKey: key };
    const more = (finding: InventoryFinding) => (
        <>
            <ShowFlagged finding={finding} labels={UPDATE_FLAGS} noun="update" show={(flag) => showIn("updates", () => updates.setFilter("flags", [flag]))} />
            <ShowFlagged
                finding={finding}
                labels={REPOSITORY_FLAGS}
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
                collected={(res) => `${res.items} items`}
            />
            {audit.collected ? (
                <>
                    <Summary {...host} />
                    <AuditFindings audit={audit} more={more} />
                    <ItemSection<UpdateRow>
                        {...items}
                        type="update"
                        id="updates"
                        title="Pending updates"
                        aside={t("system:packageAudit.updates.aside")}
                        none={t("system:packageAudit.updates.none")}
                        state={updates}
                        noun="update"
                        flags={updates.filters.flags}
                        columns={UPDATE_COLUMNS}
                        rowID={({ update: u }) => `${u.name} ${u.arch} ${u.available}`}
                        search="Search package, version or advisory"
                    />
                    <ItemSection<RepositoryRow>
                        {...items}
                        type="repository"
                        id="repositories"
                        title="Repositories"
                        aside={t("system:packageAudit.repositories.aside")}
                        none={t("system:packageAudit.repositories.none")}
                        state={repositories}
                        noun="repository"
                        flags={repositories.filters.repo_flags}
                        columns={REPOSITORY_COLUMNS}
                        rowID={({ repository: r }) => `${r.path}:${r.line} ${r.name}`}
                        search="Search name, address or file"
                        detail={(row) => <RepositoryDetails row={row} />}
                    />
                    <ItemSection<KeyRow>
                        {...items}
                        type="key"
                        id="keys"
                        title="Trusted keys"
                        aside={t("system:packageAudit.keys.aside")}
                        none={t("system:packageAudit.keys.none")}
                        state={keys}
                        noun="key"
                        columns={KEY_COLUMNS}
                        rowID={({ key: k }) => `${k.path} ${k.fingerprint}`}
                        search="Search name, fingerprint or file"
                    />
                    <InstalledFiles {...host} listed={audit.types.changed_file ?? 0} />
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<PackageCheck />}
                    title="The updates were not collected yet"
                    description="They are read when the agent connects, on a schedule, and with “Collect now”. The host refreshes no lists and installs nothing."
                />
            )}
        </div>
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

const RESTART: Record<string, [string, Tone]> = {
    needed: ["Needed", "warning"],
    not_needed: ["Not needed", "success"],
};
const AUTOMATIC: Record<string, [string, Tone]> = {
    on: ["Installs updates", "success"],
    lists_only: ["Only looks for them", "neutral"],
    off: ["Not set up", "neutral"],
};

function Summary(props: HostProps) {
    const { data, error, refetch } = usePackageSummary(props);
    if (!data) return <StateView state="loading" what="the summary" error={error} onRetry={refetch} />;
    const find = <K extends keyof PackageAuditItem>(key: K) => data.items.find((i) => i[key])?.[key];
    const restart = find("restart");
    const automatic = find("automatic_updates");
    const [restartLabel, restartTone] = RESTART[restart?.state ?? ""] ?? ["Not known", "neutral"];
    const [automaticLabel, automaticTone] = AUTOMATIC[automatic?.state ?? ""] ?? ["Not known", "neutral"];
    return (
        <Section title="Updates" aside="As of the last collection">
            <DataList
                items={[
                    ...updateRows(find("updates"), data.items.flatMap((i) => i.patch ?? [])),
                    {
                        label: "By itself",
                        value: (
                            <State label={automaticLabel} tone={automaticTone}>
                                {automatic?.settings.map((s) => `${s.name}: ${s.value}`).join(", ")}
                            </State>
                        ),
                    },
                    {
                        label: "Restart",
                        value: (
                            <State label={restartLabel} tone={restartTone}>
                                {restart?.reason}
                                {restart?.running && ` Running: ${restart.running}.`}
                            </State>
                        ),
                    },
                ]}
            />
        </Section>
    );
}

// updateRows never shows a number that is not known as none.
function updateRows(u: PendingUpdates | undefined, patches: { name: string; severity?: string }[]) {
    const known = u?.total !== undefined;
    return [
        {
            label: "Security updates",
            value: <SecurityUpdates updates={u} />,
        },
        ...(patches.length
            ? [
                  {
                      label: "Security patches",
                      value: (
                          <span className="font-mono text-xs wrap-anywhere">
                              {patches
                                  .slice(0, MAX_PATCHES)
                                  .map((p) => (p.severity ? `${p.name} (${p.severity})` : p.name))
                                  .join(", ")}
                              {patches.length > MAX_PATCHES && " and more"}
                          </span>
                      ),
                  },
              ]
            : []),
        {
            label: "All updates",
            value: known ? (
                <span>
                    {u.total}
                    {u.total! > u.listed && <span className={note}> · the first {u.listed} are listed</span>}
                </span>
            ) : (
                <State label="Not known" tone="neutral">
                    {u?.unknown}
                </State>
            ),
        },
        {
            label: "Lists refreshed",
            value: u?.refreshed_unix ? (
                <span title={new Date(u.refreshed_unix * 1000).toLocaleString()}>
                    {fromNow(new Date(u.refreshed_unix * 1000))}
                    {u.repository && <span className={note}> · the oldest, {u.repository}</span>}
                </span>
            ) : (
                "Not known"
            ),
        },
    ];
}

const MAX_PATCHES = 20;

function SecurityUpdates({ updates: u }: { updates?: PendingUpdates }) {
    if (u?.security_total === undefined) {
        return (
            <State label="Not known" tone="neutral">
                {u?.security_reason ?? u?.unknown}
            </State>
        );
    }
    const n = u.security_total;
    const left = u.not_marked ?? 0;
    // None that is marked is not none.
    const tone = n > 0 ? "warning" : left > 0 ? "neutral" : "success";
    return (
        <State label={n > 0 ? `${n} pending` : left > 0 ? "None that is marked" : "None"} tone={tone}>
            {left > 0 && `Not known for ${left} more: the repository does not say.`}
        </State>
    );
}

function RepositoryDetails({ row: { repository: r } }: { row: RepositoryRow }) {
    const left = r.urls_total - r.urls.length;
    return (
        <DataList
            items={[
                {
                    label: "File",
                    value: (
                        <FileLink path={r.path}>
                            {r.path}:{r.line}
                        </FileLink>
                    ),
                },
                {
                    label: "Addresses",
                    value: (
                        <span className="font-mono wrap-anywhere">
                            {r.urls.join(", ") || "None"}
                            {left > 0 && ` and ${left} more`}
                        </span>
                    ),
                },
                { label: "Signature", value: r.setting ? `${signedLabel(r)}: ${r.setting}` : signedLabel(r) },
                { label: "Keys", value: <span className="font-mono wrap-anywhere">{r.keys.join(", ") || "Not limited to a key"}</span> },
                { label: "Login", value: r.login ? "Needs one, which was not collected" : "None" },
            ]}
        />
    );
}

const COUNTS: Record<string, TextKey> = { repositories_not_listed: "system:packageAudit.notListed" };

function Coverage({ audit }: { audit: HostAudit }) {
    return (
        <AuditCoverage
            audit={audit}
            counts={COUNTS}
            of="thing"
        >
            The package lists were not refreshed, so newer updates are not seen. pacman and apk never say what fixes a
            security flaw. Not seen: software installed without the package manager, such as Snap, Flatpak, pip and
            container images, and services that still use an old library. That an update is missing does not prove that the
            flaw can be used. See{" "}
            <Link to="../packages" relative="path" className={linkClass}>
                Packages
            </Link>{" "}
            for what is installed right now.
        </AuditCoverage>
    );
}
