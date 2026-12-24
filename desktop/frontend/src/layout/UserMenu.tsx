import { type ReactNode, useState } from "react";
import { BookOpen, ExternalLink, Globe, Keyboard, LogOut, MessageSquareWarning, Server, ShieldUser, SlidersHorizontal, SquareCode, User } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";

import { SessionUser, logout } from "../lib/auth";
import { GITHUB_URL, NEW_ISSUE_URL, websiteURL } from "../lib/siteLinks";

import Keys from "@/components/Keys";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { keyLabel } from "@/lib/shortcuts";
import { usePreference } from "@/lib/preferences";
import { useAccess } from "@/lib/useAccess";
import { useLanguage, useT, word } from "@/i18n";

import AgentsLink from "./AgentsLink";
import { ADMIN_PAGE, SERVERS_HREF, mayOpen } from "./nav";

const ITEM = "w-full justify-start px-2 font-normal";

interface Props {
    user: SessionUser;
    serverURL: string;
    onShortcuts: () => void;
}

// UserMenu is the menu behind the user's initials. Account is what the server knows of the
// user, Preferences what only this browser keeps. Admin is
// the tab of the server's pages, which a project does not show.
export default function UserMenu({ user, serverURL, onShortcuts }: Props) {
    const t = useT();
    const [singleKeys] = usePreference("ui.singleKeys");
    const lang = useLanguage();
    const access = useAccess();
    const initials = (user.username || "?").slice(0, 2).toUpperCase();
    const [menuOpen, setMenuOpen] = useState(false);
    const close = () => setMenuOpen(false);
    const navigate = useNavigate();

    async function handleLogout() {
        close();
        await logout();
        void navigate("/login", { replace: true });
    }

    const page = (to: string, icon: ReactNode, text: string, className = "", site?: ReactNode) => (
        <Button asChild variant="ghost" size="sm" className={`${ITEM} ${className}`}>
            {/* noreferrer: these sites must not learn the server's address. */}
            <Link to={to} onClick={close} {...(site && { target: "_blank", rel: "noreferrer" })}>
                {icon}
                {text}
                {site}
            </Link>
        </Button>
    );
    const website = (href: string, icon: ReactNode, text: string) =>
        page(href, icon, text, "", <ExternalLink className="ml-auto size-3 text-text-muted" />);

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
            {page("/account", <User />, t("layout:user.account"))}
            {page("/preferences", <SlidersHorizontal />, t("layout:user.preferences"))}
            {mayOpen(access, ADMIN_PAGE) && page(`/${ADMIN_PAGE.path}`, <ShieldUser />, ADMIN_PAGE.label)}
            <AgentsLink variant="ghost" className={`${ITEM} md:hidden`} onClick={close} />
            {/* The switcher of the top bar has it, which a phone has no room for. */}
            {page(SERVERS_HREF, <Server />, t("layout:servers.manage"), "md:hidden")}
            <div className="my-1 border-y border-border py-1">
                {page("/help", <BookOpen />, t("layout:user.help"))}
                <Button
                    variant="ghost"
                    size="sm"
                    className={`${ITEM} max-md:hidden`}
                    onClick={() => {
                        close();
                        onShortcuts();
                    }}
                >
                    <Keyboard />
                    {t("layout:user.shortcuts")}
                    <span aria-hidden className="ml-auto">
                        {singleKeys && <Keys>{keyLabel("general.overview")}</Keys>}
                    </span>
                </Button>
                {website(websiteURL(lang), <Globe />, t("layout:user.website"))}
                {website(GITHUB_URL, <SquareCode />, "GitHub")}
                {website(NEW_ISSUE_URL, <MessageSquareWarning />, t("layout:user.reportProblem"))}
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
