import type { Extension } from "@codemirror/state";
import { useQuery } from "@tanstack/react-query";

import { inferLanguage } from "./paths";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

/**
 * Loads the CodeMirror grammar of a language. The variants (jsx, typescript) are in the
 * key, so .ts and .tsx do not share one.
 */
async function loadExtension(lang: string, jsx: boolean, typescript: boolean): Promise<Extension | null> {
    switch (lang) {
        case "json": {
            const m = await import("@codemirror/lang-json");
            return m.json();
        }
        case "javascript": {
            const m = await import("@codemirror/lang-javascript");
            return m.javascript({ jsx, typescript });
        }
        case "python": {
            const m = await import("@codemirror/lang-python");
            return m.python();
        }
        case "shell": {
            const m = await import("@codemirror/legacy-modes/mode/shell");
            const { StreamLanguage } = await import("@codemirror/language");
            return StreamLanguage.define(m.shell);
        }
        default:
            return null;
    }
}

export function useLanguageExtension(path: string): Extension | null {
    const lang = inferLanguage(path);
    const jsx = /\.(jsx|tsx)$/i.test(path);
    const typescript = /\.tsx?$/i.test(path);

    const { data } = useQuery({
        queryKey: ["codemirrorLanguage", lang, jsx, typescript] as const,
        queryFn: () => loadExtension(lang, jsx, typescript),
        // A grammar module does not change under us.
        staleTime: Infinity,
        gcTime: Infinity,
        meta: NOT_OF_PAGE,
        refetchOnWindowFocus: false,
    });
    return data ?? null;
}
