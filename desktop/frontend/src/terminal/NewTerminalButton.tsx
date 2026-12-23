import { ChevronDown, Plus, TerminalSquare } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router-dom";

import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { hostHref } from "@/layout/nav";
import { useShell } from "@/layout/ProjectShell";
import { useRouteHost } from "@/layout/useRouteHost";
import { hostName } from "@/lib/hostName";
import { useHostPages } from "@/lib/queries/hosts";
import { rememberedShell } from "@/lib/terminalShells";
import { useAccess } from "@/lib/useAccess";

import { CustomShellDialog, ShellMenuItems } from "./ShellMenu";
import { type ShellEntry, useTerminals, whyNoTerminal } from "./terminals";
import { useT } from "@/i18n";

// The palette finds the rest.
const MAX_HOSTS = 20;
const ONLINE = { status: ["online"], sort: "hostname" };

// NewTerminalButton opens another terminal: on the active terminal's host,
// else on the host whose page is open. The arrow beside it picks the shell
// or another host. `labelled` is its form in the empty dock.
export default function NewTerminalButton({ active, labelled = false }: { active?: ShellEntry; labelled?: boolean }) {
    const t = useT();
    const openShell = useTerminals((s) => s.openShell);
    const { project } = useShell();
    const target = useTarget(active);
    const [custom, setCustom] = useState(false);

    const open = (shell?: string) => target && openShell({ ...target, shell });
    const name = target && hostName(target.host);
    return (
        <span className="inline-flex shrink-0 items-center">
            {labelled && target && (
                <Button size="sm" onClick={() => open()}>
                    <TerminalSquare />
                    {t("terminal:openOn", { host: name! })}
                </Button>
            )}
            {!labelled && (
                <Button
                    variant="ghost"
                    size="icon-xs"
                    className="size-7 text-text-secondary"
                    disabled={!target}
                    aria-label={t("terminal:new")}
                    title={name && t("terminal:newOn", { host: name })}
                    onClick={() => open()}
                >
                    <Plus className="size-4!" />
                </Button>
            )}
            <DropdownMenu>
                <DropdownMenuTrigger asChild disabled={!project}>
                    {labelled ? (
                        <Button variant="outline" size="sm" className="ml-2">
                            {t("terminal:chooseHost")}
                            <ChevronDown />
                        </Button>
                    ) : (
                        <Button
                            variant="ghost"
                            size="icon-xs"
                            className="text-text-secondary"
                            aria-label={t("terminal:choose")}
                            title={t("terminal:choose")}
                        >
                            <ChevronDown />
                        </Button>
                    )}
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" side="top" className="min-w-55">
                    {target && (
                        <>
                            <DropdownMenuLabel>{t("terminal:newOnWith", { host: name! })}</DropdownMenuLabel>
                            <ShellMenuItems
                                os={target.host.os}
                                current={rememberedShell(target.host.id)}
                                onPick={open}
                                onCustom={() => setCustom(true)}
                            />
                            {active && <GoToHost {...active} />}
                            <DropdownMenuSeparator />
                        </>
                    )}
                    <OtherHosts besides={target?.host.id} />
                </DropdownMenuContent>
            </DropdownMenu>
            <CustomShellDialog os={target?.host.os} open={custom} onOpenChange={setCustom} onSubmit={open} />
        </span>
    );
}

// useTarget is the host another terminal opens on, if there is one that
// takes it.
function useTarget(active: ShellEntry | undefined): Pick<ShellEntry, "host" | "projectID"> | undefined {
    const { project } = useShell();
    const { host } = useRouteHost();
    const access = useAccess(project?.id);
    if (active) return { host: active.host, projectID: active.projectID };
    if (!project || !host || whyNoTerminal(host, access)) return undefined;
    return { host, projectID: project.id };
}

function GoToHost({ host, projectID }: Pick<ShellEntry, "host" | "projectID">) {
    const t = useT();
    const slug = useShell().projects.find((p) => p.id === projectID)?.slug;
    const navigate = useNavigate();
    if (!slug) return null;
    return (
        <DropdownMenuItem onSelect={() => void navigate(hostHref(slug, host.id))} className="pl-8">
            {t("terminal:goTo", { host: hostName(host) })}
        </DropdownMenuItem>
    );
}

// OtherHosts lists the project's hosts that take a terminal. It asks for
// them once the menu is open.
function OtherHosts({ besides }: { besides: string | undefined }) {
    const t = useT();
    const openShell = useTerminals((s) => s.openShell);
    const { project } = useShell();
    const access = useAccess(project?.id);
    const online = useHostPages(project?.id ?? "", ONLINE);
    const hosts = (online.items ?? []).filter((h) => h.id !== besides && !whyNoTerminal(h, access));
    return (
        <>
            <DropdownMenuLabel>{t("terminal:openOnOther")}</DropdownMenuLabel>
            {hosts.length === 0 && (
                <DropdownMenuItem disabled>{online.items ? t("terminal:noOther") : t("common:state.loadingShort")}</DropdownMenuItem>
            )}
            {hosts.slice(0, MAX_HOSTS).map((h) => (
                <DropdownMenuItem key={h.id} onSelect={() => project && openShell({ projectID: project.id, host: h })}>
                    {hostName(h)}
                </DropdownMenuItem>
            ))}
            {(hosts.length > MAX_HOSTS || online.hasMore) && (
                <DropdownMenuItem disabled>{t("terminal:more")}</DropdownMenuItem>
            )}
        </>
    );
}
