import { AppWindow, Plus, Search } from "lucide-react";
import { useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";

import Keys from "@/components/Keys";
import RefreshButton from "@/components/RefreshButton";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useHostTabs } from "@/hosttabs/tabs";
import { useTabActions } from "@/hosttabs/useOpenHosts";
import type { Host, Project } from "@/lib/api";
import type { SessionUser } from "@/lib/auth";
import { hostName } from "@/lib/hostName";
import { useHostSuggestions } from "@/lib/queries/hosts";
import { ariaKeys, keyLabel } from "@/lib/shortcuts";
import { hostState } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";

import AgentsLink from "./AgentsLink";
import { CrumbSlash, SwitchCrumb } from "./Crumb";
import { hostHref, sameSectionHref } from "./nav";
import { useShell } from "./ProjectShell";
import ServerSwitcher from "./ServerSwitcher";
import UserMenu from "./UserMenu";
import { useRouteHost } from "./useRouteHost";
import type { Command } from "./commandRank";
import { useT } from "@/i18n";

interface Props {
    user: SessionUser;
    serverURL: string;
    // False on the page of all servers.
    inServer: boolean;
    onAddServer: () => void;
    onManageServers: () => void;
    onSearch: () => void;
    onShortcuts: () => void;
}

// TopBar is the first row of the header: where you are (server, project,
// host, each with its switcher), search, AI agents, refresh, and the user menu. On a phone the
// server is left to the command palette.
export default function TopBar({ user, serverURL, inServer, onAddServer, onManageServers, onSearch, onShortcuts }: Props) {
    const t = useT();
    const { project, createProject } = useShell();
    const { hostID } = useRouteHost();
    const { can } = useAccess(project?.id);
    return (
        <div data-testid="top-bar" className="flex h-14 items-center justify-between gap-3 px-4 md:px-8">
            <nav aria-label={t("layout:location")} className="flex min-w-0 items-center gap-1">
                <Link
                    to="/projects"
                    aria-label={t("layout:home")}
                    className="inline-flex h-8 shrink-0 items-center gap-2 pr-2 text-base font-semibold"
                >
                    <svg aria-hidden width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round">
                        <path d="M8 2l6 6-6 6-6-6z" />
                    </svg>
                    <span className="max-md:hidden">Platypus</span>
                </Link>
                {inServer && (
                    <span className="flex min-w-0 items-center gap-1 max-md:hidden">
                        <CrumbSlash />
                        <ServerSwitcher onAddServer={onAddServer} onManageServers={onManageServers} />
                    </span>
                )}
                {project && (
                    <>
                        <CrumbSlash />
                        <ProjectCrumb project={project} canCreate={can("projects:create")} onCreate={createProject} />
                    </>
                )}
                {project && hostID && (
                    <>
                        <CrumbSlash />
                        <HostCrumb project={project} hostID={hostID} />
                    </>
                )}
            </nav>
            <div className="flex shrink-0 items-center gap-3">
                <SearchButton onClick={onSearch} />
                <AgentsLink variant="outline" className="aria-[current=page]:bg-accent max-md:hidden dark:aria-[current=page]:bg-accent" />
                <RefreshButton />
                <UserMenu user={user} serverURL={serverURL} onShortcuts={onShortcuts} />
            </div>
        </div>
    );
}

function ProjectCrumb({ project, canCreate, onCreate }: { project: Project; canCreate: boolean; onCreate: () => void }) {
    const t = useT();
    const { projects } = useShell();
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const commands = projects.map(
        (p): Command => ({
            id: p.id,
            group: t("layout:nav.projects"),
            label: p.name,
            hint: p.slug,
            current: p.id === project.id,
            run: () => void navigate(sameSectionHref(p.slug, pathname)),
        }),
    );
    return (
        <SwitchCrumb
            what="project"
            current={project.name}
            commands={commands}
            data-testid="project-switcher-trigger"
            footer={(close) => (
                <>
                    <Button asChild variant="ghost" size="sm" className="w-full justify-start px-2 font-normal">
                        <Link to="/projects" onClick={close}>
                            {t("layout:allProjects")}
                        </Link>
                    </Button>
                    {canCreate && (
                        <Button
                            variant="ghost"
                            size="sm"
                            className="w-full justify-start px-2 font-normal"
                            onClick={() => {
                                close();
                                onCreate();
                            }}
                        >
                            <Plus />
                            {t("layout:newProject")}
                        </Button>
                    )}
                </>
            )}
        />
    );
}

// hostCommand is a host as an entry of a searchable list.
export function hostCommand(h: Host, group: string, run: () => void): Command {
    return {
        id: `host-${h.id}`,
        group,
        label: hostName(h),
        hint: h.primary_ip || h.os,
        keywords: [h.hostname, h.os, h.platform, h.machine_id, h.primary_ip].filter(Boolean).join(" "),
        icon: <StatusDot tone={hostState(h).tone} title={hostState(h).label} />,
        run,
    };
}

// HostCrumb goes to another host, on the same view.
function HostCrumb({ project, hostID }: { project: Project; hostID: string }) {
    const t = useT();
    const navigate = useNavigate();
    const { host, view } = useRouteHost();
    const [open, setOpen] = useState(false);
    const [typed, setTyped] = useState("");
    const { hosts, more } = useHostSuggestions(project.id, typed, open);
    const inTabs = useHostTabs((s) => s.tabs.length > 0);
    const { keep } = useTabActions();
    return (
        <SwitchCrumb
            what="host"
            current={host ? hostName(host) : t("layout:host")}
            commands={hosts.map((h) => ({
                ...hostCommand(h, t("layout:nav.hosts"), () => void navigate(hostHref(project.slug, h.id, view))),
                current: h.id === hostID,
            }))}
            more={more}
            onQuery={setTyped}
            onOpenChange={(o) => {
                setOpen(o);
                setTyped("");
            }}
            data-testid="host-switcher-trigger"
            footer={(close) =>
                !inTabs &&
                host && (
                    <Button
                        variant="ghost"
                        size="sm"
                        className="w-full justify-start px-2 font-normal"
                        onClick={() => {
                            close();
                            keep();
                        }}
                    >
                        <AppWindow />
                        <span className="truncate">{t("layout:hostTabs.keep", { host: hostName(host) })}</span>
                    </Button>
                )
            }
        />
    );
}

function SearchButton({ onClick }: { onClick: () => void }) {
    const t = useT();
    return (
        <Button
            variant="outline"
            size="sm"
            onClick={onClick}
            data-testid="top-bar-search"
            aria-keyshortcuts={ariaKeys("general.palette")}
            className="font-normal text-text-secondary max-lg:size-8 max-lg:p-0! max-md:size-9 lg:pr-2"
        >
            <Search className="size-3.5!" />
            <span className="w-44 text-left max-lg:sr-only">{t("layout:searchPrompt")}</span>
            <span aria-hidden className="max-lg:hidden">
                <Keys>{keyLabel("general.palette")}</Keys>
            </span>
        </Button>
    );
}
