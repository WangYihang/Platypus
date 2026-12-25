import { useQuery } from "@tanstack/react-query";
import { useCallback } from "react";
import { useNavigate } from "react-router-dom";

import StateView from "@/components/StateView";
import { useT } from "@/i18n";
import { projectHref } from "@/layout/nav";
import { useProjectSlug } from "@/layout/useRouteHost";
import { getProjectDisplay, listProjects, type Project } from "@/lib/api";
import { isForbidden } from "@/lib/apiError";
import { qk } from "@/lib/queryKeys";

import Message from "./Message";
import { useDisplay } from "./useDisplay";
import { useFullscreenLeft } from "./wall";
import Wall from "./Wall";

// BigScreen is a project in large numbers, for somebody who is signed in. It
// shows what they may see, and nothing that visitors may not.
export default function BigScreen() {
    const t = useT();
    const slug = useProjectSlug();
    const projects = useQuery({ queryKey: qk.projects(), queryFn: listProjects, refetchOnWindowFocus: false });
    const project = projects.data?.find((p) => p.slug === slug);
    if (project) return <SignedIn key={project.id} project={project} />;
    if (projects.isPending || projects.error) {
        return <StateView state="loading" what={t("layout:project.this")} error={projects.error} onRetry={projects.refetch} />;
    }
    return <StateView state="empty" title={t("layout:project.notFound")} description={t("layout:project.notFoundWhy", { slug: slug ?? "" })} />;
}

function SignedIn({ project }: { project: Project }) {
    const t = useT();
    const navigate = useNavigate();
    const read = useCallback(() => getProjectDisplay(project.id), [project.id]);
    const shown = useDisplay(read, isForbidden);
    const exit = useCallback(() => {
        if (document.fullscreenElement) void document.exitFullscreen();
        void navigate(projectHref(project.slug, "overview"));
    }, [navigate, project.slug]);
    useFullscreenLeft(exit);
    if (shown.ended) return <Message>{t("bigScreen:noAccess")}</Message>;
    return <Wall shown={shown} onExit={exit} />;
}
