import { useState } from "react";
import { Bot, ChevronDown, LogOut, MoreHorizontal, SlidersHorizontal, User } from "lucide-react";
import { useNavigate, NavLink } from "react-router-dom";

import { SessionUser, logout } from "../lib/auth";
import { MCP_DOCS_URL } from "../lib/docsLinks";
import { font, palette, space } from "./theme";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

interface Props {
    user: SessionUser;
    serverURL: string;
    // stack (default) — vertical block used as the bottom anchor of a
    // sidebar: avatar + username/role on the left, MoreHorizontal
    // popover trigger on the right. Retained for any consumer still
    // rendering a vertical layout.
    // compact — single inline trigger (avatar + initials + chevron)
    // used in TopBar's right cluster.
    variant?: "stack" | "compact";
}

// UserMenu is the dropdown anchored on the user's avatar. Lives in
// TopBar's right cluster (compact variant). Surfaces personal
// destinations only — Account, Preferences, Logout. Admin (Users /
// Access Control / Settings) is a global top-tab, not a UserMenu
// entry, so the menu stays focused on "things only this user cares
// about".
//
// Account vs Preferences:
//   · Account → /account → user-self, server-side state (password,
//     identity). Bookmarkable, deep-linkable.
//   · Preferences → /preferences → browser-local state (UI density,
//     terminal font, default Fleet view). Lives in localStorage and
//     doesn't sync across devices.
export default function UserMenu({ user, serverURL, variant = "stack" }: Props) {
    const initials = (user.username || "?").slice(0, 2).toUpperCase();
    const [menuOpen, setMenuOpen] = useState(false);
    const navigate = useNavigate();

    async function handleLogout() {
        setMenuOpen(false);
        await logout();
        void navigate("/login", { replace: true });
    }

    const popoverContent = (
        <PopoverContent align="end" side={variant === "compact" ? "bottom" : "top"} className="w-[220px] p-1">
            <div className="mb-2 pb-2 border-b border-border px-2 pt-1">
                <div className="font-semibold text-text-primary text-sm">
                    {user.username}
                </div>
                <div className="text-xs text-text-muted">
                    {roleLabel(user.role)} · {hostOf(serverURL)}
                </div>
            </div>
            <NavLink
                to="/account"
                className="pl-popover-btn"
                onClick={() => setMenuOpen(false)}
            >
                <User className="size-3.5" />
                <span>Account</span>
            </NavLink>
            <NavLink
                to="/preferences"
                className="pl-popover-btn"
                onClick={() => setMenuOpen(false)}
            >
                <SlidersHorizontal className="size-3.5" />
                <span>Preferences</span>
            </NavLink>
            <a
                href={MCP_DOCS_URL}
                target="_blank"
                rel="noopener noreferrer"
                className="pl-popover-btn"
                onClick={() => setMenuOpen(false)}
            >
                <Bot className="size-3.5" />
                <span>MCP / AI agents</span>
            </a>
            <button type="button" className="pl-popover-btn" onClick={handleLogout}>
                <LogOut className="size-3.5" />
                <span>Log out</span>
            </button>
        </PopoverContent>
    );

    if (variant === "compact") {
        return (
            <Popover open={menuOpen} onOpenChange={setMenuOpen}>
                <PopoverTrigger asChild>
                    <button
                        type="button"
                        aria-label="User menu"
                        data-testid="user-menu-trigger"
                        className="pl-breadcrumb-pill"
                    >
                        <span
                            aria-hidden
                            className="grid place-items-center size-5 rounded-full border border-border-strong bg-surface-hover text-xs font-semibold text-text-primary"
                        >
                            {initials}
                        </span>
                        <ChevronDown className="size-3 text-text-muted" />
                    </button>
                </PopoverTrigger>
                {popoverContent}
            </Popover>
        );
    }

    return (
        <div
            style={{
                display: "flex",
                alignItems: "center",
                gap: space[2],
                padding: `${space[2]} ${space[3]}`,
                borderTop: `1px solid ${palette.border}`,
            }}
        >
            <div className="grid place-items-center flex-shrink-0 size-8 rounded-full border border-border-strong bg-surface-hover text-xs font-semibold text-text-primary">
                {initials}
            </div>
            <div style={{ flex: 1, minWidth: 0 }}>
                <div
                    style={{
                        color: palette.textPrimary,
                        fontSize: font.size.sm,
                        fontWeight: 500,
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                    }}
                >
                    {user.username}
                </div>
                <div style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                    {roleLabel(user.role)}
                </div>
            </div>
            <Popover open={menuOpen} onOpenChange={setMenuOpen}>
                <PopoverTrigger asChild>
                    <button
                        type="button"
                        aria-label="User menu"
                        className="cursor-pointer rounded p-1 text-text-muted hover:bg-surface-hover hover:text-text-primary"
                    >
                        <MoreHorizontal className="size-4" />
                    </button>
                </PopoverTrigger>
                {popoverContent}
            </Popover>
        </div>
    );
}

function roleLabel(role: SessionUser["role"]): string {
    switch (role) {
        case "admin":
            return "Admin";
        case "operator":
            return "Operator";
        case "viewer":
            return "Viewer";
        default:
            return role;
    }
}

function hostOf(url: string): string {
    try {
        return new URL(url).host;
    } catch {
        return url;
    }
}
