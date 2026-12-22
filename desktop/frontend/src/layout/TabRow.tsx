import { ChevronRight } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import { Button } from "@/components/ui/button";
import { hasRole } from "@/lib/roles";

import { activePage } from "./nav";
import { pendingLabel, useNavScope } from "./SubNav";

// TabRow is the second row of the header: the project's pages, or the
// server's outside a project. On a phone it scrolls, and a chevron says so.
export default function TabRow() {
    const { pages, path, role, pending, href } = useNavScope();
    const tabs = pages.filter((p) => hasRole(role, p.minRole));
    const active = activePage(tabs, path);
    const row = useRef<HTMLElement>(null);
    const [more, setMore] = useState(false);

    const measure = useCallback(() => {
        const el = row.current;
        if (el) setMore(el.scrollLeft + el.clientWidth < el.scrollWidth - 8);
    }, []);
    // After every render: the tabs and their counts come and go.
    useEffect(measure);
    useEffect(() => {
        window.addEventListener("resize", measure);
        return () => window.removeEventListener("resize", measure);
    }, [measure]);
    const activePath = active?.path;
    useEffect(() => {
        if (activePath) row.current?.querySelector("[aria-current]")?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    }, [activePath]);

    return (
        <div className="relative">
            <nav
                ref={row}
                aria-label="Main"
                onScroll={measure}
                className="flex overflow-x-auto px-1 [scrollbar-width:none] md:px-5"
            >
                {tabs.map((t) => (
                    <Link
                        key={t.path}
                        to={href(t)}
                        aria-current={t === active ? "page" : undefined}
                        className="inline-flex h-11 shrink-0 items-center gap-2 border-b-2 border-transparent px-3 text-sm font-medium whitespace-nowrap text-text-secondary -outline-offset-2 hover:text-text-primary aria-[current=page]:border-text-primary aria-[current=page]:text-text-primary"
                    >
                        {t.label}
                        {t.pending && <CountBadge count={pending} label={pendingLabel(pending)} />}
                    </Link>
                ))}
            </nav>
            {more && (
                <Button
                    variant="ghost"
                    // A pointer shortcut; the keyboard reaches every tab.
                    tabIndex={-1}
                    aria-hidden
                    onClick={() => row.current?.scrollBy({ left: 200, behavior: "smooth" })}
                    className="absolute top-0 right-0 h-11 w-14 justify-end rounded-none bg-linear-to-r from-transparent to-rail to-45% pr-2 hover:bg-transparent"
                >
                    <ChevronRight />
                </Button>
            )}
        </div>
    );
}
