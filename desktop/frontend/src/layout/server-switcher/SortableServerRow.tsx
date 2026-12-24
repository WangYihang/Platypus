import { CSSProperties, useState } from "react";
import { GripVertical, LogOut, Pencil, Trash2 } from "lucide-react";
import { useSortable } from "@dnd-kit/sortable";
import { CSS as DndCSS } from "@dnd-kit/utilities";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/cn";

import { font, palette, radius } from "../theme";
import {
    ServerProfile,
    avatarFor,
    renameServer,
} from "../../lib/servers";
import { ConnectionState } from "../../lib/notify";
import { forgetAndRemoveServer, forgetServer } from "../../lib/auth";
import { useUnread } from "../../lib/unread";

import { useConnectionState, useHasPersistedSession } from "./hooks";
import FormDialog from "@/components/FormDialog";
import ConfirmDialog from "@/components/ConfirmDialog";
import Field from "@/components/Field";
import { useT } from "@/i18n";

interface Props {
    profile: ServerProfile;
    index: number;
    active: boolean;
    onActivate: () => void;
    onCloseMenu: () => void;
}

// One row inside the ServerSwitcher dropdown. Includes its own
// rename / remove dialogs because both are scoped to the row.
export default function SortableServerRow({
    profile,
    index,
    active,
    onActivate,
    onCloseMenu,
}: Props) {
    const t = useT();
    const { attributes, listeners, setNodeRef, transform, transition, isDragging } =
        useSortable({ id: profile.id });
    const avatar = avatarFor(profile);
    const state = useConnectionState(profile.id);
    const unread = useUnread(profile.id);
    const loggedIn = useHasPersistedSession(profile.id);
    const dotColor = dotColorForState(state, loggedIn);

    const [renameOpen, setRenameOpen] = useState(false);
    const [renameValue, setRenameValue] = useState(profile.name);
    const [removeOpen, setRemoveOpen] = useState(false);

    const commitRename = () => {
        const next = renameValue.trim();
        if (next && next !== profile.name) {
            renameServer(profile.id, next);
        }
        setRenameOpen(false);
    };

    const shortcut =
        index < 9
            ? (typeof navigator !== "undefined" && /Mac/i.test(navigator.platform)
                  ? "⌘"
                  : /* i18n-ignore: a key */ "Ctrl") +
              (index + 1)
            : null;

    const rowStyle: CSSProperties = {
        transform: DndCSS.Transform.toString(transform),
        transition,
        opacity: isDragging ? 0.5 : 1,
    };

    return (
        <>
            <div
                ref={setNodeRef}
                data-testid={`server-row-${index}`}
                data-active={active || undefined}
                className={cn(
                    "group flex items-center gap-2 rounded-md px-1.5 py-1 text-xs",
                    active && "bg-accent",
                    !active && "hover:bg-accent/60",
                )}
                style={rowStyle}
            >
                <button
                    type="button"
                    aria-label={t("layout:servers.drag")}
                    {...attributes}
                    {...listeners}
                    className="flex size-6 cursor-grab touch-none items-center justify-center text-text-muted opacity-0 transition-opacity group-hover:opacity-100 pointer-coarse:opacity-100 focus-visible:opacity-100"
                    onClick={(e) => e.stopPropagation()}
                >
                    <GripVertical className="size-3.5" />
                </button>
                <button
                    type="button"
                    onClick={onActivate}
                    aria-label={t("layout:servers.switchTo", { name: profile.name })}
                    className="flex min-w-0 flex-1 items-center gap-2 text-left"
                >
                    <span
                        aria-hidden
                        style={{
                            position: "relative",
                            width: 22,
                            height: 22,
                            borderRadius: radius.sm,
                            background: avatar.bg,
                            color: avatar.fg,
                            display: "inline-flex",
                            alignItems: "center",
                            justifyContent: "center",
                            fontSize: font.size.xs,
                            fontWeight: 600,
                            flexShrink: 0,
                        }}
                    >
                        {avatar.letter}
                        <span
                            aria-hidden
                            style={{
                                position: "absolute",
                                right: -2,
                                bottom: -2,
                                width: 8,
                                height: 8,
                                borderRadius: radius.pill,
                                background: dotColor,
                                border: `1.5px solid ${palette.surface}`,
                            }}
                        />
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col leading-tight">
                        <span className="flex items-center gap-1.5 truncate">
                            <span
                                data-testid={
                                    active ? "rail-active-indicator" : undefined
                                }
                                className="truncate font-medium text-text-primary"
                            >
                                {profile.name}
                            </span>
                            {unread > 0 && !active && (
                                <span
                                    aria-label={t("layout:servers.unread", { n: unread })}
                                    className="rounded-full bg-danger-solid px-1 text-xs font-semibold text-on-solid"
                                >
                                    {unread > 99 ? "99+" : unread}
                                </span>
                            )}
                        </span>
                        <span
                            title={profile.url}
                            className="truncate font-mono text-xs text-text-muted pointer-coarse:wrap-anywhere pointer-coarse:whitespace-normal"
                        >
                            {profile.url}
                        </span>
                    </span>
                </button>
                {/* Hidden, the buttons take no room from the name, but the keyboard still reaches them. */}
                <span className="flex w-0 items-center gap-0.5 overflow-hidden group-hover:w-auto focus-within:w-auto pointer-coarse:w-auto">
                    <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t("common:actions.rename")}
                        title={t("common:actions.rename")}
                        onClick={(e) => {
                            e.stopPropagation();
                            setRenameValue(profile.name);
                            setRenameOpen(true);
                        }}
                    >
                        <Pencil className="size-3" />
                    </Button>
                    {loggedIn && (
                        <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            aria-label={t("layout:servers.signOut")}
                            title={t("layout:servers.signOut")}
                            onClick={(e) => {
                                e.stopPropagation();
                                forgetServer(profile.id);
                            }}
                        >
                            <LogOut className="size-3" />
                        </Button>
                    )}
                    <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t("common:actions.remove")}
                        title={t("common:actions.remove")}
                        onClick={(e) => {
                            e.stopPropagation();
                            setRemoveOpen(true);
                        }}
                    >
                        <Trash2 className="size-3 text-danger" />
                    </Button>
                </span>
                {shortcut && (
                    <span className="font-mono text-xs text-text-muted pointer-coarse:hidden">
                        {shortcut}
                    </span>
                )}
            </div>

            <FormDialog
                open={renameOpen}
                onOpenChange={setRenameOpen}
                title={t("layout:servers.rename.title")}
                description={t("layout:servers.rename.description")}
                submitDisabled={!renameValue.trim()}
                onSubmit={commitRename}
            >
                <Field label={t("layout:servers.rename.name")}>
                    <Input autoFocus value={renameValue} onChange={(e) => setRenameValue(e.target.value)} />
                </Field>
            </FormDialog>

            <ConfirmDialog
                open={removeOpen}
                onOpenChange={setRemoveOpen}
                title={t("layout:servers.remove.title", { name: profile.name })}
                description={t("layout:servers.remove.description")}
                confirmLabel={t("common:actions.remove")}
                destructive
                onConfirm={() => {
                    forgetAndRemoveServer(profile.id);
                    onCloseMenu();
                }}
            />
        </>
    );
}

function dotColorForState(state: ConnectionState, loggedIn: boolean): string {
    if (!loggedIn) return palette.textMuted;
    switch (state) {
        case "connected":
            return palette.success;
        case "connecting":
            return palette.warning;
        case "errored":
            return palette.danger;
        case "closed":
        case "idle":
        default:
            return palette.textMuted;
    }
}
