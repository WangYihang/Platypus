import { Suspense, useMemo } from "react";

import CopyButton from "@/components/CopyButton";
import GuideLink from "@/components/GuideLink";
import { lazyPart } from "@/components/lazyPart";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useT, withTexts } from "@/i18n";
import type { AccessProblem } from "@/lib/api";
import type { Guide } from "@/lib/docsLinks";

import { byLine } from "./problems";
import type { AccessData } from "./useAccessData";

const JSONEditor = lazyPart(withTexts(() => import("./JSONEditor"), "access"));

// TextView is the document as JSON, each mistake in its line.
export default function TextView({
    text,
    onChange,
    problems,
    explain,
    data,
    guide,
}: {
    data: AccessData;
    guide: Guide;
    text: string;
    onChange: (text: string) => void;
    problems: readonly AccessProblem[] | undefined;
    explain: (p: AccessProblem) => string;
}) {
    const t = useT();
    const notes = useMemo(
        () => new Map([...byLine(problems ?? [])].map(([line, list]) => [line, list.map(explain)])),
        // explain is new with each render, but depends on the same text.
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [problems, t],
    );
    const words = useMemo(
        () => [
            ...data.all.filter((p) => data.held.has(p)).map((p) => ({ label: p, detail: data.describe(p) })),
            ...data.projects.map((p) => ({ label: p.slug, detail: p.name })),
        ],
        [data],
    );
    // Of a field that is there twice, one would be lost.
    const tidy = problems?.every((p) => p.code !== "duplicate_field") ? tidied(text) : "";
    return (
        <>
            <Suspense fallback={<StateView state="loading" />}>
                <JSONEditor text={text} onChange={onChange} notes={notes} words={words} />
            </Suspense>
            <div className="flex flex-wrap items-center gap-2">
                <CopyButton text={text} />
                <Button type="button" size="sm" variant="outline" disabled={!tidy} onClick={() => onChange(tidy)}>
                    {t("access:tidy")}
                </Button>
                <Button asChild size="sm" variant="outline">
                    <GuideLink guide={guide} className="no-underline">{t("access:format")}</GuideLink>
                </Button>
            </div>
        </>
    );
}

/** The text with the usual spaces, or "" if it is no JSON. */
function tidied(text: string): string {
    try {
        return JSON.stringify(JSON.parse(text), null, 2);
    } catch {
        return "";
    }
}
