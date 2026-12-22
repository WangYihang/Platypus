import { useState } from "react";
import { Bot, LogOut, SlidersHorizontal, User } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";

import { SessionUser, logout } from "../lib/auth";
import { MCP_DOCS_URL } from "../lib/docsLinks";

import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

const ITEM = "w-full justify-start px-2 font-normal";

interface Props {
    user: SessionUser;
    serverURL: string;
}

// UserMenu is the menu behind the user's initials in the top bar. It has
// personal destinations only; Admin is a tab.
//
// Account vs Preferences:
//   · Account → /account → user-self, server-side state (password,
//     identity). Bookmarkable, deep-linkable.
//   · Preferences → /preferences → browser-local state (UI density,
//     terminal font, default Fleet view). Lives in localStorage and
//     doesn't sync across devices.
export default function UserMenu({ user, serverURL }: Props) {
    const initials = (user.username || "?").slice(0, 2).toUpperCase();
    const [menuOpen, setMenuOpen] = useState(false);
    const navigate = useNavigate();

    async function handleLogout() {
        setMenuOpen(false);
        await logout();
        void navigate("/login", { replace: true });
    }

    const popoverContent = (
        <PopoverContent align="end" className="w-[220px] p-1">
            <div className="mb-2 pb-2 border-b border-border px-2 pt-1">
                <div className="font-semibold text-text-primary text-sm">
                    {user.username}
                </div>
                <div className="text-xs text-text-muted">
                    {roleLabel(user.role)} · {hostOf(serverURL)}
                </div>
            </div>
            <Button asChild variant="ghost" size="sm" className={ITEM}>
                <Link to="/account" onClick={() => setMenuOpen(false)}>
                    <User />
                    Account
                </Link>
            </Button>
            <Button asChild variant="ghost" size="sm" className={ITEM}>
                <Link to="/preferences" onClick={() => setMenuOpen(false)}>
                    <SlidersHorizontal />
                    Preferences
                </Link>
            </Button>
            <Button asChild variant="ghost" size="sm" className={ITEM}>
                <a href={MCP_DOCS_URL} target="_blank" rel="noopener noreferrer" onClick={() => setMenuOpen(false)}>
                    <Bot />
                    MCP / AI agents
                </a>
            </Button>
            <Button variant="ghost" size="sm" className={ITEM} onClick={() => void handleLogout()}>
                <LogOut />
                Log out
            </Button>
        </PopoverContent>
    );

    return (
        <Popover open={menuOpen} onOpenChange={setMenuOpen}>
            <PopoverTrigger asChild>
                <Button
                    variant="outline"
                    size="icon-sm"
                    aria-label={`User menu, signed in as ${user.username}`}
                    data-testid="user-menu-trigger"
                    className="rounded-full text-xs font-semibold max-md:size-9"
                >
                    {initials}
                </Button>
            </PopoverTrigger>
            {popoverContent}
        </Popover>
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
