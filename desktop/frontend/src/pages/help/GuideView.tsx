import { useLayoutEffect, useRef } from "react";
import { useLocation } from "react-router-dom";

import type { Guide, Pictures } from "../../../vite/guides/types";
import GuideText from "./GuideText";
import { useGuidesVersion } from "./useGuidesVersion";
import { Alert } from "@/components/ui/alert";
import { newestGuideURL } from "@/lib/guideLinks";
import { usePageTitle } from "@/lib/pageTitle";
import { useLanguage, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

/** One guide, scrolled to the section in the address. */
export default function GuideView({ guide, pictures }: { guide: Guide; pictures: Pictures }) {
    const t = useT();
    const lang = useLanguage();
    const heading = usePageTitle();
    const top = useRef<HTMLElement>(null);
    const { hash, key } = useLocation();
    const release = useGuidesVersion();
    // key: a click on the link of the section that is open already.
    useLayoutEffect(() => {
        const section = hash && document.getElementById(decodeURIComponent(hash.slice(1)));
        (section || top.current)?.scrollIntoView();
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [guide, hash, key]);
    // Its content comes from the text.
    // oxlint-disable-next-line jsx-a11y/anchor-has-content
    const newest = <a href={newestGuideURL(lang, guide.slug)} target="_blank" rel="noreferrer" className="underline underline-offset-2" />;
    return (
        <article ref={top} className="max-w-180">
            <h1 ref={heading} lang={guide.lang} className="text-xl font-semibold tracking-tight">{guide.title}</h1>
            <p className="mt-2 mb-4 text-xs text-text-muted">
                {guide.ofEdition ? null : release ? (
                    <Trans k="help:version" values={{ version: release }} parts={{ newest }} />
                ) : (
                    <Trans k="help:development" parts={{ newest }} />
                )}
            </p>
            {lang === "zh-CN" && guide.lang === "en" && <Alert tone="info" className="mb-4">{t("help:english")}</Alert>}
            <div lang={guide.lang}>
                <GuideText guide={guide} pictures={pictures} tag={release ?? "main"} />
            </div>
        </article>
    );
}
