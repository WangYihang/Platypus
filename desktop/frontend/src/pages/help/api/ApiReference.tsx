import { useLayoutEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";

import ApiOperation from "./ApiOperation";
import "./api.css";
import { apiPath } from "./slug";
import { useApiReference } from "./useApiReference";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { usePageTitle } from "@/lib/pageTitle";
import { useT } from "@/i18n";

/** The routes of the server: all groups, or the one in the address, scrolled to the route in it. */
export default function ApiReference({ group: id }: { group: string }) {
    const t = useT();
    const { data: groups, version, error, refetch } = useApiReference();
    const heading = usePageTitle();
    const top = useRef<HTMLElement>(null);
    const [lang, setLang] = useState("curl");
    const { hash, key } = useLocation();
    // key: a click on the link of the route that is open already.
    useLayoutEffect(() => {
        const route = hash && document.getElementById(decodeURIComponent(hash.slice(1)));
        (route || top.current)?.scrollIntoView();
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [groups, id, hash, key]);
    if (!groups) return <StateView state="loading" what={t("help:api.title")} error={error} onRetry={refetch} />;
    const group = groups.find((g) => g.id === id);
    if (id && !group) {
        return (
            <StateView
                state="empty"
                title={t("help:api.notFound")}
                action={<Button asChild size="sm" variant="outline"><Link to={apiPath()}>{t("help:api.title")}</Link></Button>}
            />
        );
    }
    return (
        <article ref={top} className="guide-text api-reference max-w-180">
            <h1 ref={heading} lang={group && "en"} className="text-xl font-semibold tracking-tight text-text-primary">{group ? `API: ${group.title}` : t("help:api.title")}</h1>
            {version && <p className="text-xs text-text-muted">{t("help:api.of", { version })}</p>}
            {group ? (
                <>
                    <p lang="en">{group.description}</p>
                    {group.operations.map((op) => <ApiOperation key={op.id} op={op} lang={lang} onLang={setLang} />)}
                </>
            ) : (
                <>
                    <p>{t("help:api.intro")}</p>
                    <p><Link to="/help/api">{t("help:api.guide")}</Link></p>
                    <p>{t("help:api.variables")}</p>
                    <ul className="fields" lang="en">
                        {groups.map((g) => (
                            <li key={g.id}>
                                <Link to={apiPath(g.id)}>{g.title}</Link>
                                <p>{g.description}</p>
                            </li>
                        ))}
                    </ul>
                </>
            )}
        </article>
    );
}
