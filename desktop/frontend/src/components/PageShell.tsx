import { ArrowLeft } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import { usePageTitle } from "@/lib/pageTitle";

interface Props {
    // The list this page belongs to, linked above the title.
    back?: { to: string; label: string };
    title: ReactNode;
    subtitle?: ReactNode;
    // Badges beside the title, such as <Badge tone="success" dot>.
    status?: ReactNode;
    actions?: ReactNode;
    // Switches between the views of this page.
    tabs?: ReactNode;
    // The page lays out its own edges (split panels, nested routes).
    flush?: boolean;
    children: ReactNode;
}

// PageShell is a page: its heading, its actions and the scrolling content
// below them.
export default function PageShell({
    back,
    title,
    subtitle,
    status,
    actions,
    tabs,
    flush = false,
    children,
}: Props) {
    return (
        <div className="flex h-full flex-col">
            <PageHeading back={back} title={title} subtitle={subtitle} status={status} actions={actions} tabs={tabs} />
            {flush ? (
                <div className="flex min-h-0 flex-1 flex-col">{children}</div>
            ) : (
                <PageBody>{children}</PageBody>
            )}
        </div>
    );
}

// PageBody is the scrolling content: a column with the page's margins. A
// view inside a flush PageShell uses it to get the same margins.
// The margins are inside the scroller, not its padding: a table's header
// would stick below that. Rows are as high as their content: an automatic
// row could shrink a card, which clips what overflows it (#525).
export function PageBody({ children }: { children: ReactNode }) {
    return (
        <div className="min-h-0 flex-1 overflow-auto">
            <div className="grid auto-rows-max grid-cols-[minmax(0,1fr)] gap-4 px-4 pt-1 pb-8 md:px-8">{children}</div>
        </div>
    );
}

// PageHeading is the heading alone, for a page inside another page's shell.
export function PageHeading({
    back,
    title,
    subtitle,
    status,
    actions,
    tabs,
}: Omit<Props, "children" | "flush">) {
    const heading = usePageTitle();
    return (
        <header className="flex flex-wrap items-center gap-x-4 gap-y-3 px-4 pt-5 pb-4 md:px-8 md:pt-6">
            <div className="min-w-0 grow">
                {back && (
                    <Link
                        to={back.to}
                        className="mb-1 inline-flex items-center gap-1 text-sm text-text-secondary hover:text-text-primary"
                    >
                        <ArrowLeft className="size-3.5" />
                        {back.label}
                    </Link>
                )}
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <h1 ref={heading} className="min-w-0 truncate text-xl max-md:line-clamp-2 max-md:whitespace-normal font-semibold tracking-tight">{title}</h1>
                    {status}
                </div>
                {subtitle && <div className="mt-1 text-sm text-text-secondary">{subtitle}</div>}
            </div>
            {tabs}
            {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
        </header>
    );
}
