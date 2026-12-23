import { useMemo } from "react";
import { Link, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, ExternalLink, ShieldAlert, ShieldCheck } from "lucide-react";

import { Badge } from "@/components/ui/badge";

import { font, palette, radius, space } from "../../layout/theme";
import {
    capabilityMeta,
    sortCapabilities,
} from "../../lib/capabilities";
import {
    MarketplacePlugin,
    pluginVersions,
} from "../../lib/api/marketplace";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { FIXED_TABLE } from "@/lib/useTableState";
import { severityTone } from "@/lib/severity";
import { PageBody } from "@/components/PageShell";
import { usePageTitle } from "@/lib/pageTitle";
import { locale, type T, useT } from "@/i18n";

// PluginDetailPage is the destination at /marketplace/plugins/:id —
// where an operator clicking a card on the marketplace listing lands
// to read the full plugin shape before authorising an install.
//
// The page shows:
//   · header (name, version, author, license, homepage)
//   · description
//   · capability list with risk metadata + human-readable labels
//   · version history (newest-first)
//
// Install-from-here is intentionally NOT in this page yet — that
// flow's natural home is the per-host PluginsTab (operator first
// picks the agent, *then* the plugin), and the dialog there does
// the cap confirmation already. Adding a global agent picker on
// this page would duplicate that surface area.
export default function PluginDetailPage() {
    const t = useT();
    const { pluginID } = useParams();
    const id = pluginID ?? "";

    const versions = useQuery({
        queryKey: ["marketplace", "versions", id],
        queryFn: () => pluginVersions(id),
        enabled: id !== "",
        refetchOnWindowFocus: false,
    });

    const latest = useMemo<MarketplacePlugin | undefined>(() => {
        const data = versions.data;
        if (!data || data.length === 0) return undefined;
        // Versions are returned newest-first by the catalog query.
        // Cross-check against latest_version when available — gives
        // us the actual latest even if the sort changes upstream.
        return (
            data.find((v) => v.version === v.latest_version) ?? data[0]
        );
    }, [versions.data]);

    const columns = useMemo(() => versionColumns(t, latest?.latest_version), [t, latest]);

    if (!versions.data) {
        return (
            <PageBody>
                <BackLink />
                <StateView state="loading" what={t("plugins:detail.what")} error={versions.error} onRetry={versions.refetch} />
            </PageBody>
        );
    }

    if (!latest) {
        return (
            <PageBody>
                <BackLink />
                <StateView state="empty"
                    title={t("plugins:detail.notFound")}
                    description={t("plugins:detail.notFoundWhy", { id })}
                />
            </PageBody>
        );
    }

    return (
        <PageBody>
            <BackLink />
            <Header plugin={latest} />
            {latest.description && (
                <p style={{ margin: 0, fontSize: font.size.sm, color: palette.textSecondary }}>
                    {latest.description}
                </p>
            )}
            <CapabilitiesSection plugin={latest} />
            <Section title={t("plugins:detail.versions")}>
                <DataTable<MarketplacePlugin>
                    mode="complete"
                    id="plugin-versions"
                    noun="version"
                    state={FIXED_TABLE}
                    columns={columns}
                    rows={versions.data}
                    rowID={(v) => v.version}
                    empty={<StateView state="empty" title={t("plugins:detail.noVersions")} />}
                />
            </Section>
        </PageBody>
    );
}

function BackLink() {
    const t = useT();
    return (
        <Link
            to="/marketplace"
            style={{
                display: "inline-flex",
                alignItems: "center",
                gap: space[1],
                fontSize: font.size.xs,
                color: palette.textMuted,
                textDecoration: "none",
            }}
        >
            <ArrowLeft className="size-3.5" />
            {t("plugins:detail.back")}
        </Link>
    );
}

function Header({ plugin }: { plugin: MarketplacePlugin }) {
    const t = useT();
    const heading = usePageTitle();
    return (
        <header style={{ display: "flex", flexDirection: "column", gap: space[1] }}>
            <div style={{ display: "flex", alignItems: "baseline", gap: space[2] }}>
                <h1
                    ref={heading}
                    style={{
                        margin: 0,
                        fontSize: font.size.lg,
                        fontWeight: 600,
                        color: palette.textPrimary,
                    }}
                >
                    {plugin.name}
                </h1>
                <Mono color={palette.textMuted}>
                    v{plugin.version}
                </Mono>
            </div>
            <div
                style={{
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                    fontFamily: font.mono,
                }}
            >
                {plugin.plugin_id}
            </div>
            <div
                style={{
                    display: "flex",
                    flexWrap: "wrap",
                    gap: space[3],
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                    marginTop: space[1],
                }}
            >
                {plugin.author && <span>{t("plugins:detail.by", { author: plugin.author })}</span>}
                {plugin.license && <span>{plugin.license}</span>}
                {plugin.homepage && (
                    <a
                        href={plugin.homepage}
                        target="_blank"
                        rel="noreferrer"
                        style={{
                            color: palette.accent,
                            textDecoration: "none",
                            display: "inline-flex",
                            alignItems: "center",
                            gap: 2,
                        }}
                    >
                        {t("plugins:detail.homepage")}
                        <ExternalLink className="size-3" />
                    </a>
                )}
            </div>
        </header>
    );
}

function CapabilitiesSection({ plugin }: { plugin: MarketplacePlugin }) {
    const t = useT();
    if (!plugin.capabilities?.length) {
        return (
            <section>
                <h2 style={sectionHeader}>{t("plugins:capabilities")}</h2>
                <p style={{ margin: 0, fontSize: font.size.xs, color: palette.textMuted }}>
                    {t("plugins:detail.noCapabilities")}
                </p>
            </section>
        );
    }
    const sorted = sortCapabilities(plugin.capabilities.map((f) => ({ family: f })));
    return (
        <section>
            <h2 style={sectionHeader}>{t("plugins:capabilities")}</h2>
            <ul
                style={{
                    listStyle: "none",
                    padding: 0,
                    margin: 0,
                    display: "flex",
                    flexDirection: "column",
                    gap: space[1],
                }}
            >
                {sorted.map(({ family }) => {
                    const meta = capabilityMeta(family);
                    return (
                        <li
                            key={family}
                            style={{
                                display: "flex",
                                alignItems: "flex-start",
                                gap: space[2],
                                padding: space[2],
                                border: `1px solid ${palette.border}`,
                                borderRadius: radius.md,
                            }}
                        >
                            <RiskIcon risk={meta.risk} />
                            <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
                                <div
                                    style={{
                                        display: "flex",
                                        gap: space[2],
                                        alignItems: "center",
                                    }}
                                >
                                    <span style={{ fontSize: font.size.sm, fontWeight: 600 }}>
                                        {meta.label}
                                    </span>
                                    <Badge tone={severityTone(meta.risk)}>{t(`plugins:risk.${meta.risk}`)}</Badge>
                                    <span
                                        style={{
                                            fontSize: font.size.xs,
                                            fontFamily: font.mono,
                                            color: palette.textMuted,
                                        }}
                                    >
                                        {family}
                                    </span>
                                </div>
                                <span style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                                    {meta.summary}
                                </span>
                            </div>
                        </li>
                    );
                })}
            </ul>
        </section>
    );
}

const versionColumns = (t: T, latest?: string): CompleteColumn<MarketplacePlugin>[] => [
    {
        id: "version",
        header: t("plugins:version"),
        primary: true,
        cell: (v) => (
            <>
                <span className="font-mono">{v.version}</span>
                {v.version === latest && <Badge className="ml-2">{t("plugins:detail.latest")}</Badge>}
            </>
        ),
    },
    {
        id: "cached",
        header: t("plugins:detail.cached"),
        phone: "left",
        className: "text-text-secondary",
        cell: (v) => new Date(v.fetched_at_unix * 1000).toLocaleString(locale()),
    },
    {
        id: "capabilities",
        header: t("plugins:capabilities"),
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        cell: (v) => v.capabilities?.join(", ") || "—",
    },
];

function RiskIcon({ risk }: { risk: "low" | "medium" | "high" }) {
    if (risk === "high") return <ShieldAlert className="size-4 text-danger mt-0.5" />;
    if (risk === "medium") return <ShieldAlert className="size-4 text-warning mt-0.5" />;
    return <ShieldCheck className="size-4 text-success mt-0.5" />;
}

const sectionHeader: React.CSSProperties = {
    margin: 0,
    fontSize: font.size.base,
    fontWeight: 600,
    color: palette.textPrimary,
    marginBottom: space[2],
};
