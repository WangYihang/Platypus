import { useEffect, useRef } from "react";

import { Button } from "@/components/ui/button";
import { focusOr } from "@/lib/returnFocus";
import { useT } from "@/i18n";

/** The rows of a list, or else what can be used in it. */
function lines(list: Element | null | undefined): HTMLElement[] {
    const rows = [...(list?.querySelectorAll<HTMLElement>("[data-row]") ?? [])];
    return rows.length > 0 ? rows : [...(list?.querySelectorAll<HTMLElement>("a[href], button") ?? [])];
}

// LoadMoreButton is the footer of a paged list, after it in the page: it
// fetches (or shows) the next page. Render it only while there is one.
export default function LoadMoreButton({
    loading,
    onClick,
    label,
}: {
    loading?: boolean;
    onClick: () => void;
    label?: string;
}) {
    const t = useT();
    const box = useRef<HTMLDivElement>(null);
    const pressed = useRef<{ list: Element | null | undefined; last?: HTMLElement; byPointer: boolean } | null>(null);
    useEffect(() => {
        // A button that is busy loses the focus. After a click the new rows
        // stay in view; the keyboard goes on from the button.
        if (!loading && pressed.current && document.activeElement === document.body)
            box.current?.querySelector("button")?.focus({ preventScroll: pressed.current.byPointer });
    }, [loading]);
    // With the last page the button goes: the first new row gets the focus.
    useEffect(
        () => () => {
            const was = pressed.current;
            if (!was?.list?.isConnected || document.activeElement !== document.body) return;
            const all = lines(was.list);
            focusOr(all[(was.last ? all.indexOf(was.last) : -1) + 1] ?? was.last);
        },
        [],
    );
    return (
        <div ref={box} className="flex justify-center p-4">
            <Button
                variant="outline"
                size="sm"
                loading={loading}
                onClick={(e) => {
                    const list = box.current?.previousElementSibling;
                    pressed.current = { list, last: lines(list).at(-1), byPointer: e.detail > 0 };
                    onClick();
                }}
                data-testid="load-more"
            >
                {label ?? t("common:loadMore")}
            </Button>
        </div>
    );
}
