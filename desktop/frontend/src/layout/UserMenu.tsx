import { useState } from "react";
import { BookOpen, ExternalLink, Globe, LogOut, MessageSquareWarning, Server, ShieldUser, SlidersHorizontal, SquareCode, User } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";

import { SessionUser, logout } from "../lib/auth";
import { GITHUB_URL, NEW_ISSUE_URL, websiteURL } from "../lib/docsLinks";
import { useGuideURL } from "../lib/useGuideURL";

import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useAccess } from "@/lib/useAccess";
import { useLanguage, useT, word } from "@/i18n";

import AgentsLink from "./AgentsLink";
import { ADMIN_PAGE, SERVERS_HREF, mayOpen } from "./nav";

const ITEM = "w-full justify-start px-2 font-normal";

interface Props {
    user: SessionUser;
    serverURL: string;
}

// UserMenu is the menu behind the user's initials. Account is what the server knows of the
// user, Preferences what only this browser keeps. Admin is
// the tab of the server's pages, which a project does not show.
export default function UserMenu({ user, serverURL }: Props) {
    const t = useT();
    const lang = useLanguage();
    const guideURL = useGuideURL();
    const access = useAccess();
    const initials = (user.username || "?").slice(0, 2).toUpperCase();
    const [menuOpen, setMenuOpen] = useState(false);
    const navigate = useNavigate();

    async function handleLogout() {
        setMenuOpen(false);
        await logout();
        void navigate("/login", { replace: true });
    }

    const links = [
        { href: guideURL("install"), icon: <BookOpen />, text: t("layout:user.docs") },
        { href: websiteURL(lang), icon: <Globe />, text: t("layout:user.website") },
        { href: GITHUB_URL, icon: <SquareCode />, text: "GitHub" },
        { href: NEW_ISSUE_URL, icon: <MessageSquareWarning />, text: t("layout:user.reportProblem") },
    ];

    const popoverContent = (
        <PopoverContent align="end" aria-label={user.username} className="w-[220px] p-1">
            <div className="mb-2 pb-2 border-b border-border px-2 pt-1">
                <div className="font-semibold text-text-primary text-sm">
                    {user.username}
                </div>
                <div className="text-xs text-text-muted">
                    {word("common:roles", user.role)} · {hostOf(serverURL)}
                </div>
            </div>
            <Button asChild variant="ghost" size="sm" className={ITEM}>
                <Link to="/account" onClick={() => setMenuOpen(false)}>
                    <User />
                    {t("layout:user.account")}
                </Link>
            </Button>
            <Button asChild variant="ghost" size="sm" className={ITEM}>
                <Link to="/preferences" onClick={() => setMenuOpen(false)}>
                    <SlidersHorizontal />
                    {t("layout:user.preferences")}
                </Link>
            </Button>
            {mayOpen(access, ADMIN_PAGE) && (
                <Button asChild variant="ghost" size="sm" className={ITEM}>
                    <Link to={`/${ADMIN_PAGE.path}`} onClick={() => setMenuOpen(false)}>
                        <ShieldUser />
                        {ADMIN_PAGE.label}
                    </Link>
                </Button>
            )}
            <AgentsLink variant="ghost" className={`${ITEM} md:hidden`} onClick={() => setMenuOpen(false)} />
            {/* The switcher of the top bar has it, which a phone has no room for. */}
            <Button asChild variant="ghost" size="sm" className={`${ITEM} md:hidden`}>
                <Link to={SERVERS_HREF} onClick={() => setMenuOpen(false)}>
                    <Server />
                    {t("layout:servers.manage")}
                </Link>
            </Button>
            <div className="my-1 border-y border-border py-1">
                {links.map(({ href, icon, text }) => (
                    <Button key={href} asChild variant="ghost" size="sm" className={ITEM}>
                        {/* noreferrer: these sites must not learn the server's address. */}
                        <a href={href} target="_blank" rel="noreferrer" onClick={() => setMenuOpen(false)}>
                            {icon}
                            {text}
                            <ExternalLink className="ml-auto size-3 text-text-muted" />
                        </a>
                    </Button>
                ))}
            </div>
            <Button variant="ghost" size="sm" className={ITEM} onClick={() => void handleLogout()}>
                <LogOut />
                {t("layout:user.logOut")}
            </Button>
        </PopoverContent>
    );

    return (
        <Popover open={menuOpen} onOpenChange={setMenuOpen}>
            <PopoverTrigger asChild>
                <Button
                    variant="outline"
                    size="icon-sm"
                    aria-label={t("layout:user.menu", { user: user.username })}
                    data-testid="user-menu-trigger"
                    className="rounded-full text-xs font-semibold max-md:size-9"
                >
                    <span aria-hidden>{initials}</span>
                </Button>
            </PopoverTrigger>
            {popoverContent}
        </Popover>
    );
}


function hostOf(url: string): string {
    try {
        return new URL(url).host;
    } catch {
        return url;
    }
}
