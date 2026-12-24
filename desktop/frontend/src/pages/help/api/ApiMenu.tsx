import { Link } from "react-router-dom";

import { searchRoutes } from "./search";
import { apiPath } from "./slug";
import { useApiReference } from "./useApiReference";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

/** The groups of routes in the list beside the page, or the routes that match. The page says when they cannot be read. */
export default function ApiMenu({ group, query }: { group?: string; query: string }) {
    const t = useT();
    const { data: groups = [], isSuccess } = useApiReference();
    if (!query.trim()) {
        return (
            <ul lang="en" className="mb-1 border-l border-border pl-4">
                {groups.map((g) => (
                    <li key={g.id}>
                        <Link
                            to={apiPath(g.id)}
                            aria-current={g.id === group ? "page" : undefined}
                            className={cn("block py-1 text-sm text-text-secondary hover:text-text-primary", g.id === group && "font-medium text-text-primary")}
                        >
                            {g.title}
                        </Link>
                    </li>
                ))}
            </ul>
        );
    }
    const hits = searchRoutes(groups, query);
    if (isSuccess && hits.length === 0) return <p role="status" className="text-sm text-text-muted">{t("help:api.noMatch")}</p>;
    return (
        <ul lang="en" className="flex flex-col gap-1">
            {hits.map(({ group: g, op }) => (
                <li key={op.id}>
                    <Link to={apiPath(g.id, op.id)} className="block rounded-md px-2 py-1.5 hover:bg-surface">
                        <span className="block text-sm font-medium">{op.title}</span>
                        <span className="block text-xs text-text-muted">{g.title}</span>
                        <code className="block font-mono text-xs break-all text-text-secondary">{op.method} {op.path}</code>
                    </Link>
                </li>
            ))}
        </ul>
    );
}
