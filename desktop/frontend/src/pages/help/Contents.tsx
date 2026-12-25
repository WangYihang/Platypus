import { type ReactNode, useMemo } from "react";
import { Link } from "react-router-dom";

import type { GuideGroup } from "../../../vite/guides/types";
import { apiPath } from "./api/slug";
import { search, sections } from "./search";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

const LINK = "block py-1 text-sm text-text-secondary hover:text-text-primary";

/** The list of all guides, with the sections of the one that is open. `routes` are the groups of the API reference while that is open. */
export function Contents({ groups, open, routes, className }: { groups: readonly GuideGroup[]; open?: string; routes?: ReactNode; className?: string }) {
    const t = useT();
    const reference = (
        <section className="mb-6">
            <h2 className="mb-1 text-sm font-semibold">API</h2>
            <Link to={apiPath()} aria-current={apiPath() === `/help/${open}` ? "page" : undefined} className={cn(LINK, routes && "font-medium text-text-primary")}>
                {t("help:api.title")}
            </Link>
            {routes}
        </section>
    );
    return (
        <nav aria-label={t("help:guides")} className={className}>
            {routes && reference}
            {groups.map((group) => (
                <section key={group.title} className="mb-6">
                    <h2 className="mb-1 text-sm font-semibold">{group.title}</h2>
                    <ul>
                        {group.guides.map((guide) => (
                            <li key={guide.slug} lang={guide.lang}>
                                <Link
                                    to={`/help/${guide.slug}`}
                                    aria-current={guide.slug === open ? "page" : undefined}
                                    className={cn(LINK, guide.slug === open && "font-medium text-text-primary")}
                                >
                                    {guide.title}
                                </Link>
                                {guide.slug === open && (
                                    <ul className="mb-1 border-l border-border pl-4">
                                        {guide.headings.filter((h) => h.depth === 2).map((h) => (
                                            <li key={h.id}>
                                                <Link to={`#${h.id}`} className={LINK}>{h.text}</Link>
                                            </li>
                                        ))}
                                    </ul>
                                )}
                            </li>
                        ))}
                    </ul>
                </section>
            ))}
            {!routes && reference}
        </nav>
    );
}

export function Results({ groups, query }: { groups: readonly GuideGroup[]; query: string }) {
    const t = useT();
    const all = useMemo(() => sections(groups), [groups]);
    const hits = useMemo(() => search(all, query), [all, query]);
    if (hits.length === 0) return <p role="status" className="text-sm text-text-muted">{t("help:noMatch")}</p>;
    return (
        <ul className="flex flex-col gap-1">
            {hits.map((hit) => (
                <li key={hit.to}>
                    <Link to={hit.to} className="block rounded-md px-2 py-1.5 hover:bg-surface">
                        <span className="block text-sm font-medium">{hit.heading ?? hit.guide}</span>
                        {hit.heading && <span className="block text-xs text-text-muted">{hit.guide}</span>}
                        <span className="mt-0.5 line-clamp-3 text-xs break-words text-text-secondary">{hit.excerpt}</span>
                    </Link>
                </li>
            ))}
        </ul>
    );
}
