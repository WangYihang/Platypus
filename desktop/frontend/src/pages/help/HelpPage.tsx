import { Suspense, useState } from "react";
import { Link, useParams } from "react-router-dom";

import type { GuideGroup, Pictures } from "../../../vite/guides/types";
import { apiGroup } from "./api/slug";
import { Contents, Results } from "./Contents";
import GuideView from "./GuideView";
import { useGuidesVersion } from "./useGuidesVersion";
import "./help.css";
import Disclosure from "@/components/Disclosure";
import { lazyPart } from "@/components/lazyPart";
import PageShell from "@/components/PageShell";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Button } from "@/components/ui/button";
import { useLanguage, useT, withTexts } from "@/i18n";

interface Guides {
    groups: readonly GuideGroup[];
    pictures: Pictures;
}

const withGuides = (load: () => Promise<Guides>) =>
    lazyPart(async () => {
        const { groups, pictures } = await load();
        return { default: () => <Help groups={groups} pictures={pictures} /> };
    });
const HELP = {
    "en-US": withGuides(() => import("virtual:guides/en")),
    "zh-CN": withGuides(() => import("virtual:guides/zh")),
};

// They read the description of the whole API.
const ApiReference = lazyPart(withTexts(() => import("./api/ApiReference"), "help"));
const ApiMenu = lazyPart(withTexts(() => import("./api/ApiMenu"), "help"));

/** The guides of this version, which are part of the web UI (vite/guides). */
export default function HelpPage() {
    const Page = HELP[useLanguage()];
    return (
        <Suspense fallback={<StateView state="loading" />}>
            <Page />
        </Suspense>
    );
}

export function Help({ groups, pictures }: Guides) {
    const t = useT();
    const slug = useParams()["*"];
    const version = useGuidesVersion();
    const [query, setQuery] = useState("");
    const guide = groups.flatMap((g) => g.guides).find((g) => g.slug === slug);
    const group = apiGroup(slug ?? "");
    const inApi = group !== undefined;
    const search = <Toolbar search={{ value: query, onChange: setQuery, placeholder: t(inApi ? "help:api.search" : "help:search") }} />;
    const routes = inApi && <Suspense><ApiMenu group={group} query={query} /></Suspense>;
    const results = query.trim() && (routes || <Results groups={groups} query={query} />);
    if (!slug) {
        return (
            <PageShell title={t("help:title")} subtitle={version && t("help:of", { version })}>
                {search}
                {results || <Contents groups={groups} className="guide-list" />}
            </PageShell>
        );
    }
    return (
        <div className="guide-panes px-4 pt-5 md:px-8 md:pt-6">
            <aside className="flex shrink-0 flex-col gap-4 md:w-70">
                {search}
                {results && <div className="guide-results">{results}</div>}
                {!results && <Contents groups={groups} open={slug} routes={routes} className="max-md:hidden" />}
                {!results && (
                    <div className="md:hidden">
                        {/* Closed again on the next guide. */}
                        <Disclosure key={slug} summary={t("help:all")}>
                            <Contents groups={groups} open={slug} routes={routes} />
                        </Disclosure>
                    </div>
                )}
            </aside>
            <div className="min-w-0 grow">
                {inApi ? (
                    <Suspense fallback={<StateView state="loading" />}>
                        <ApiReference group={group} />
                    </Suspense>
                ) : guide ? (
                    <GuideView guide={guide} pictures={pictures} />
                ) : (
                    <StateView
                        state="empty"
                        title={t("help:notFound")}
                        description={t("help:notFoundWhy")}
                        action={
                            <Button asChild size="sm" variant="outline">
                                <Link to="/help">{t("help:all")}</Link>
                            </Button>
                        }
                    />
                )}
            </div>
        </div>
    );
}
