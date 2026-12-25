import { Suspense } from "react";
import { Link } from "react-router-dom";

import { lazyPart } from "@/components/lazyPart";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import ViewTabs from "@/components/ViewTabs";
import { useT, withTexts } from "@/i18n";
import { projectHref } from "@/layout/nav";
import type { HostSummary, Project } from "@/lib/api";
import { cn } from "@/lib/cn";

import type { Source } from "./attention";
import { type HostsView, useHostsView } from "./hostsView";

// Each brings its library and its data, and only when it is shown.
const OverviewMap = lazyPart(withTexts(() => import("./OverviewMap"), "overview", "topology"));
const HostTopology = lazyPart(withTexts(() => import("@/pages/fleet/HostTopology"), "topology"));

const VIEWS = ["flat", "globe", "topology"] as const satisfies HostsView[];

/** So few hosts need no more than the lower card. */
const FEW = 6;
const heightOf = (hosts?: HostSummary) =>
    hosts && hosts.approved <= FEW ? { wide: "sm:h-62", always: "h-62" } : { wide: "sm:h-90", always: "h-90" };

// HostsCard is the hosts on the map or as a graph, as the Hosts page has
// them. Which of these is chosen by the hosts, until somebody chooses another.
// A project without hosts has none.
export default function HostsCard({ project, hosts }: { project: Project; hosts: Source<HostSummary> }) {
    const t = useT();
    const { view, automatic, choose } = useHostsView(project.id, !!hosts.data?.approved || !!hosts.error);
    if (hosts.data?.approved === 0) return null;
    const height = heightOf(hosts.data);
    const loading = !hosts.data && !hosts.error;
    return (
        <Section
            title={t("layout:nav.hosts")}
            aside={
                <div className="flex items-center gap-3">
                    <ViewTabs
                        value={view ?? "flat"}
                        onChange={choose}
                        options={VIEWS.map((value) => ({ value, label: t(`overview:hostViews.${value}`), title: value === automatic ? t("overview:hostViews.automatic") : undefined }))}
                        data-testid="overview-hosts-switch"
                    />
                    <Link to={projectHref(project.slug, `hosts/${view === "topology" ? "topology" : "map"}`)} className="hover:underline">
                        {t("overview:openFull")}
                    </Link>
                </div>
            }
        >
            <div
                className={cn(
                    "flex flex-col justify-center-safe overflow-auto rounded-lg border border-border",
                    height.wide,
                    // The map has the list under it on a phone, and is as high as both.
                    (view === "topology" || !view) && height.always,
                )}
            >
                {!view || loading ? (
                    <Skeleton className="size-full rounded-none" data-testid="overview-skeleton" />
                ) : (
                    // The key: one project's hosts never stand in for another's.
                    <Suspense key={project.id} fallback={<StateView state="loading" />}>
                        {view === "topology" ? (
                            <HostTopology project={project} pageScrolls />
                        ) : (
                            <OverviewMap
                                project={project}
                                kind={view}
                                instead={
                                    <Button size="sm" variant="outline" onClick={() => choose("topology")}>
                                        {t("overview:showTopology")}
                                    </Button>
                                }
                            />
                        )}
                    </Suspense>
                )}
            </div>
        </Section>
    );
}
