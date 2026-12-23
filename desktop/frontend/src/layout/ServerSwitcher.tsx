import { Suspense, useCallback, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { Plus, Settings } from "lucide-react";

import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

import { CrumbButton } from "./Crumb";
import {
    ServerProfile,
    avatarFor,
} from "../lib/servers";
import { switchServer } from "../lib/auth";

import {
    useActiveServer,
    useActiveServerId,
    useServerList,
} from "./server-switcher/hooks";
import { lazyPart } from "@/components/lazyPart";
import { useT } from "@/i18n";

// The rows bring the library that drags them.
const ServerRows = lazyPart(() => import("./server-switcher/ServerRows"));
const ROW_HEIGHT = 40;

interface Props {
    onAddServer: () => void;
    onManageServers: () => void;
}

// ServerSwitcher is the server step of the location: its menu lists the
// saved servers (drag to reorder), and adds or manages them.
export default function ServerSwitcher({ onAddServer, onManageServers }: Props) {
    const t = useT();
    const profiles = useServerList();
    const activeId = useActiveServerId();
    const active = useActiveServer();
    const navigate = useNavigate();
    const location = useLocation();
    const [open, setOpen] = useState(false);

    const onRowClick = useCallback(
        async (profile: ServerProfile) => {
            setOpen(false);
            const { loggedIn } = await switchServer(profile.id);
            if (loggedIn) return;
            void navigate("/login", {
                state: {
                    serverId: profile.id,
                    serverURL: profile.url,
                    from: location,
                },
            });
        },
        [navigate, location],
    );

    return (
        <DropdownMenu open={open} onOpenChange={setOpen}>
            <DropdownMenuTrigger asChild>
                <CrumbButton
                    data-testid="server-switcher-trigger"
                    aria-label={active ? t("layout:servers.current", { name: active.name }) : t("layout:servers.select")}
                >
                    <span
                        aria-hidden
                        className="grid size-5 shrink-0 place-items-center rounded-sm border border-border-strong text-xs font-semibold"
                    >
                        {active && avatarFor(active).letter}
                    </span>
                    <span className="max-w-40 truncate">{active?.name ?? t("layout:servers.none")}</span>
                </CrumbButton>
            </DropdownMenuTrigger>
            <DropdownMenuContent
                align="start"
                sideOffset={4}
                className="w-[280px] p-1"
                data-testid="server-switcher-menu"
            >
                <DropdownMenuLabel className="px-2 py-1 text-xs text-text-muted">
                    {t("layout:nav.servers")}
                </DropdownMenuLabel>
                {/* As high as the rows that come. */}
                <Suspense fallback={<div style={{ height: profiles.length * ROW_HEIGHT }} aria-busy />}>
                    <ServerRows
                        profiles={profiles}
                        activeId={activeId}
                        onActivate={(p) => void onRowClick(p)}
                        onCloseMenu={() => setOpen(false)}
                    />
                </Suspense>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                    onSelect={() => {
                        setOpen(false);
                        onAddServer();
                    }}
                    data-testid="server-switcher-add"
                    className="gap-2"
                >
                    <Plus className="size-3.5" />
                    {t("layout:servers.add")}
                </DropdownMenuItem>
                <DropdownMenuItem
                    onSelect={() => {
                        setOpen(false);
                        onManageServers();
                    }}
                    data-testid="server-switcher-manage"
                    className="gap-2"
                >
                    <Settings className="size-3.5" />
                    {t("layout:servers.manageAll")}
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
