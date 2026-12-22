import { useCallback, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { Plus, Settings } from "lucide-react";
import { DndContext, DragEndEvent } from "@dnd-kit/core";
import {
    SortableContext,
    arrayMove,
    verticalListSortingStrategy,
} from "@dnd-kit/sortable";

import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

import { useDragSensors } from "../lib/dnd";
import { CrumbButton } from "./Crumb";
import {
    ServerProfile,
    avatarFor,
    reorderServers,
} from "../lib/servers";
import { switchServer } from "../lib/auth";

import SortableServerRow from "./server-switcher/SortableServerRow";
import {
    useActiveServer,
    useActiveServerId,
    useServerList,
} from "./server-switcher/hooks";

interface Props {
    onAddServer: () => void;
    onManageServers: () => void;
}

// ServerSwitcher is the server step of the location: its menu lists the
// saved servers (drag to reorder), and adds or manages them.
export default function ServerSwitcher({ onAddServer, onManageServers }: Props) {
    const profiles = useServerList();
    const activeId = useActiveServerId();
    const active = useActiveServer();
    const navigate = useNavigate();
    const location = useLocation();
    const [open, setOpen] = useState(false);

    const sensors = useDragSensors();

    const handleDragEnd = (e: DragEndEvent) => {
        const { active: from, over } = e;
        if (!over || from.id === over.id) return;
        const ids = profiles.map((p) => p.id);
        const fromIdx = ids.indexOf(String(from.id));
        const toIdx = ids.indexOf(String(over.id));
        if (fromIdx < 0 || toIdx < 0) return;
        reorderServers(arrayMove(ids, fromIdx, toIdx));
    };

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
                    aria-label={active ? `Switch server, current ${active.name}` : "Select a server"}
                >
                    <span
                        aria-hidden
                        className="grid size-5 shrink-0 place-items-center rounded-sm border border-border-strong text-xs font-semibold"
                    >
                        {active && avatarFor(active).letter}
                    </span>
                    <span className="max-w-40 truncate">{active?.name ?? "No server"}</span>
                </CrumbButton>
            </DropdownMenuTrigger>
            <DropdownMenuContent
                align="start"
                sideOffset={4}
                className="w-[280px] p-1"
                data-testid="server-switcher-menu"
            >
                <DropdownMenuLabel className="px-2 py-1 text-xs text-text-muted">
                    Servers
                </DropdownMenuLabel>
                <DndContext sensors={sensors} onDragEnd={handleDragEnd}>
                    <SortableContext
                        items={profiles.map((p) => p.id)}
                        strategy={verticalListSortingStrategy}
                    >
                        <div className="flex flex-col gap-0.5">
                            {profiles.map((p, i) => (
                                <SortableServerRow
                                    key={p.id}
                                    profile={p}
                                    index={i}
                                    active={p.id === activeId}
                                    onActivate={() => void onRowClick(p)}
                                    onCloseMenu={() => setOpen(false)}
                                />
                            ))}
                        </div>
                    </SortableContext>
                </DndContext>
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
                    Add server…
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
                    Manage all…
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
