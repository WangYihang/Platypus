import { useMemo } from "react";
import { useSearchParams } from "react-router-dom";

// useHostTagFilter keeps the host list's tag filters in the URL as
// repeated ?tag= parameters (the same format as the hosts API), so the
// card and table views share them and a filtered list can be linked.
export function useHostTagFilter(): {
    tags: string[];
    toggle: (tag: string) => void;
    clear: () => void;
} {
    const [params, setParams] = useSearchParams();
    // params is stable until the URL changes, so tags is too and can
    // sit in dependency arrays.
    const tags = useMemo(() => params.getAll("tag"), [params]);

    function write(next: string[]) {
        const out = new URLSearchParams(params);
        out.delete("tag");
        for (const t of next) out.append("tag", t);
        setParams(out, { replace: true });
    }

    return {
        tags,
        toggle: (tag) => write(tags.includes(tag) ? tags.filter((t) => t !== tag) : [...tags, tag]),
        clear: () => write([]),
    };
}
