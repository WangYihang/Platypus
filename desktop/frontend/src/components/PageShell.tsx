import type { ReactNode } from "react";

interface Props {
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
            <PageHeading title={title} subtitle={subtitle} status={status} actions={actions} tabs={tabs} />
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
// Rows are as high as their content: an automatic row could shrink a card,
// which clips what overflows it (#525).
export function PageBody({ children }: { children: ReactNode }) {
    return (
        <div className="grid min-h-0 flex-1 auto-rows-max grid-cols-[minmax(0,1fr)] content-start gap-4 overflow-auto px-4 pt-1 pb-8 md:px-8">
            {children}
        </div>
    );
}

// PageHeading is the heading alone, for a page inside another page's shell.
export function PageHeading({
    title,
    subtitle,
    status,
    actions,
    tabs,
}: Omit<Props, "children" | "flush">) {
    return (
        <header className="flex flex-wrap items-center gap-x-4 gap-y-3 px-4 pt-5 pb-4 md:px-8 md:pt-6">
            <div className="min-w-0 grow">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <h1 className="min-w-0 truncate text-xl font-semibold tracking-tight">{title}</h1>
                    {status}
                </div>
                {subtitle && <div className="mt-1 text-sm text-text-secondary">{subtitle}</div>}
            </div>
            {tabs}
            {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
        </header>
    );
}
