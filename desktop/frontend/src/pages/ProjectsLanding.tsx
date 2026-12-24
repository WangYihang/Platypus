import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { FolderOpen, LayoutGrid, Plus } from "lucide-react";
import { useNavigate } from "react-router-dom";

import Card from "../components/Card";
import Mono from "../components/Mono";
import PageShell from "../components/PageShell";
import { useShell } from "../layout/ProjectShell";
import { font, palette, space } from "../layout/theme";
import { useActiveServer } from "../layout/server-switcher/hooks";
import { Project, listProjects } from "../lib/api";
import { qk } from "../lib/queryKeys";
import { getSessionUser } from "../lib/auth";
import { fromNow } from "../lib/time";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import StateView from "@/components/StateView";
import { projectHref } from "@/layout/nav";
import { useAccess } from "@/lib/useAccess";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// ProjectsLanding is the / and /projects route. Tile grid of every
// project the user can see; clicking a tile navigates into that
// project's overview.
export default function ProjectsLanding() {
    const t = useT();
    const { projects, loading, createProject } = useShell();
    // The shell's list, kept fresh here: it says how many hosts are online.
    useQuery({ queryKey: qk.projects(), queryFn: listProjects, refetchInterval: 60_000 });
    const server = useActiveServer()?.name;
    const navigate = useNavigate();
    const { can } = useAccess();

    const list = useMemo(
        () => [...projects].sort((a, b) => a.name.localeCompare(b.name)),
        [projects],
    );

    const mayCreate = can("projects:create");

    return (
        <PageShell
            title={t("layout:nav.projects")}
            subtitle={server && t("overview:projects.subtitle", { server })}
            actions={
                mayCreate && (
                    <Button size="sm" onClick={createProject}>
                        <Plus />
                        {t("layout:newProject")}
                    </Button>
                )
            }
        >
            {loading ? (
                <ProjectsLandingSkeleton />
            ) : list.length === 0 ? (
                <StateView state="empty"
                    icon={<FolderOpen className="size-5" />}
                    title={mayCreate ? t("overview:projects.none") : t("overview:projects.noneOfYours")}
                    description={
                        mayCreate ? (
                            t("overview:projects.howToCreate")
                        ) : (
                            <Trans
                                k="overview:projects.askAdmin"
                                values={{ user: getSessionUser()?.username ?? "" }}
                                parts={{ strong: <strong /> }}
                            />
                        )
                    }
                />
            ) : (
                <div
                    style={{
                        display: "grid",
                        gridTemplateColumns: "repeat(auto-fill, minmax(260px, 1fr))",
                        gap: space[3],
                    }}
                >
                    {list.map((p) => (
                        <ProjectTile
                            key={p.id}
                            project={p}
                            onOpen={() => navigate(projectHref(p.slug))}
                        />
                    ))}
                </div>
            )}
        </PageShell>
    );
}

// ProjectsLandingSkeleton matches the populated tile grid's column
// shape (auto-fill, minmax(260px, 1fr)) so the swap from loading to
// loaded is a content swap, not a layout pop. Six tiles is enough to
// fill a typical viewport without going overboard.
function ProjectsLandingSkeleton() {
    const tiles = Array.from({ length: 6 });
    return (
        <div
            style={{
                display: "grid",
                gridTemplateColumns: "repeat(auto-fill, minmax(260px, 1fr))",
                gap: space[3],
            }}
        >
            {tiles.map((_, i) => (
                <Card
                    key={i}
                    data-testid="project-tile-skeleton"
                >
                    <div style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
                        <div
                            style={{
                                display: "flex",
                                alignItems: "center",
                                gap: space[2],
                            }}
                        >
                            <Skeleton className="size-3.5 rounded" />
                            <Skeleton className="h-3 w-20" />
                        </div>
                        <Skeleton className="h-5 w-40" />
                        <Skeleton className="h-3 w-28" />
                    </div>
                </Card>
            ))}
        </div>
    );
}

function ProjectTile({ project, onOpen }: { project: Project; onOpen: () => void }) {
    const t = useT();
    return (
        <Card onClick={onOpen}>
            <div style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
                <div
                    style={{
                        display: "flex",
                        alignItems: "center",
                        gap: space[2],
                        color: palette.textMuted,
                        fontSize: font.size.xs,
                    }}
                >
                    <LayoutGrid className="size-3.5" />
                    <Mono>{project.slug}</Mono>
                </div>
                <div
                    style={{
                        color: palette.textPrimary,
                        fontSize: font.size.lg,
                        fontWeight: 600,
                        lineHeight: 1.2,
                    }}
                >
                    {project.name}
                </div>
                {project.host_count !== undefined && (
                    <div style={{ color: palette.textSecondary, fontSize: font.size.sm }}>
                        {t("overview:projects.hosts", { count: project.host_count, online: project.online_count ?? 0 })}
                    </div>
                )}
                <div style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                    {t("overview:projects.created", { time: fromNow(project.created_at) })}
                </div>
            </div>
        </Card>
    );
}
