import { Children, type ReactNode, useRef } from "react";
import { flushSync } from "react-dom";

import ViewTabs from "@/components/ViewTabs";
import { CODE_LANGUAGES } from "@/lib/guideText";
import { usePreference } from "@/lib/preferences";

/** The same code in several languages, one at a time. The choice counts for every guide. */
export default function CodeTabs({ languages, children }: { languages: string[]; children?: ReactNode }) {
    const [preferred, prefer] = usePreference("ui.codeLanguage");
    const bar = useRef<HTMLDivElement>(null);
    const shown = Math.max(0, languages.indexOf(preferred));

    // The blocks above change their height too; the clicked one stays where it is.
    function choose(language: string) {
        const top = () => bar.current?.getBoundingClientRect().top ?? 0;
        const before = top();
        flushSync(() => prefer(language));
        for (let e: Element | null = bar.current; e; e = e.parentElement) e.scrollTop += top() - before;
    }

    return (
        <div>
            <div ref={bar} className="mb-2">
                <ViewTabs value={languages[shown]!} onChange={choose} options={languages.map((value) => ({ value, label: CODE_LANGUAGES[value]! }))} />
            </div>
            {Children.toArray(children)[shown]}
        </div>
    );
}
