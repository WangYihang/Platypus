import { Suspense, useRef } from "react";
import { Link } from "react-router-dom";

import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import ViewTabs from "@/components/ViewTabs";
import { projectHref } from "@/layout/nav";
import type { HostSummary, Project } from "@/lib/api";
import { usePreference } from "@/lib/preferences";

import type { Source } from "./attention";
import { lazyPart } from "@/components/lazyPart";
import { useT, withTexts } from "@/i18n";

// Each brings its library and its data, and only when it is shown.
const OverviewMap = lazyPart(withTexts(() => import("./OverviewMap"), "overview", "topology"));
const HostTopology = lazyPart(withTexts(() => import("@/pages/fleet/HostTopology"), "topology"));

const VIEWS = [
    { value: "map", label: "layout:nav.map" },
    { value: "topology", label: "layout:nav.topology" },
] as const;

// HostsCard is the hosts on the map or as a graph, as the Hosts page has
// them, in a box of a fixed height. A project without hosts has none.
export default function HostsCard({ project, hosts }: { project: Project; hosts: Source<HostSummary> }) {
    const t = useT();
    const [view, setView] = usePreference("ui.overview.hosts");
    const tabs = useRef<HTMLDivElement>(null);
    if (hosts.data?.approved === 0) return null;
    const asking = !hosts.data && !hosts.error;
    return (
        <Section
            title={t("layout:nav.hosts")}
            aside={
                <div ref={tabs} className="flex items-center gap-3">
                    <ViewTabs value={view} onChange={setView} options={VIEWS.map((v) => ({ value: v.value, label: t(v.label) }))} data-testid="overview-hosts-switch" />
                    <Link to={projectHref(project.slug, `hosts/${view}`)} className="hover:underline">
                        {t("overview:openFull")}
                    </Link>
                </div>
            }
        >
            <div className="flex h-90 flex-col justify-center-safe overflow-auto rounded-lg border border-border">
                {asking ? (
                    <Skeleton className="size-full rounded-none" data-testid="overview-skeleton" />
                ) : (
                    // The key: one project's hosts never stand in for another's.
                    <Suspense key={project.id} fallback={<StateView state="loading" />}>
                        {view === "topology" ? (
                            <HostTopology project={project} pageScrolls />
                        ) : (
                            <OverviewMap
                                project={project}
                                instead={
                                    <Button
                                        size="sm"
                                        variant="outline"
                                        onClick={() => {
                                            setView("topology");
                                            // This button goes with the map.
                                            tabs.current?.querySelector<HTMLElement>("[role=tab]:last-child")?.focus();
                                        }}
                                    >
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
