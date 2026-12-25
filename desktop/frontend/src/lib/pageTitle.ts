import { useEffect, useRef } from "react";

import { useFront } from "./front";

// usePageTitle names the browser's tab, its history and its bookmarks after
// the page's heading, and tells a screen reader that the page is another
// one. The heading's element takes the ref. view is a part of the page that
// has an address of its own.
export function usePageTitle(view?: string) {
    const heading = useRef<HTMLHeadingElement>(null);
    const front = useFront();
    // The heading may come from data, so after every render.
    useEffect(() => {
        if (!front) return;
        const title = [view, heading.current?.textContent, "Platypus"].filter(Boolean);
        document.title = [...new Set(title)].join(" · ");
    });
    useEffect(
        () => () => {
            document.title = "Platypus";
        },
        [],
    );
    return heading;
}
