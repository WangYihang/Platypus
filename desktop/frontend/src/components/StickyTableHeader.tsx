import type { ComponentProps } from "react";

import { TableHeader } from "@/components/ui/table";

// StickyTableHeader stays at the top of what scrolls the table. That
// scroller must have no top padding: the header would stick below it. The
// shadow draws the header's border: the row's own is collapsed with the
// body's and scrolls away.
export default function StickyTableHeader(props: ComponentProps<"thead">) {
    return <TableHeader className="sticky top-0 z-10 bg-background shadow-[0_1px_0_var(--color-border)]" {...props} />;
}
