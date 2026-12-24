import { CircleAlert, Lock } from "lucide-react";
import type { ReactNode } from "react";

import RelativeTime from "@/components/RelativeTime";
import StatusDot from "@/components/StatusDot";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { isForbidden } from "@/lib/apiError";
import { humanizeError } from "@/lib/humanizeError";
import { spaced } from "@/lib/nouns";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

interface Message {
    icon?: ReactNode;
    title: ReactNode;
    description?: ReactNode;
    action?: ReactNode;
}

type Props =
    // No answer yet. Pass the query's error as well and the spinner gives
    // way to it. `what` completes "Loading …" and "Could not load …" in both languages.
    // `text` says it in place of "Loading …".
    | { state: "loading"; what?: string; text?: string; error?: unknown; onRetry?: () => unknown }
    // There is nothing yet.
    | ({ state: "empty" } & Message)
    // There is something, but the search and filters hide all of it.
    | { state: "no-match"; what: string; description?: string; onClear?: () => void }
    // The request failed and there is nothing to show. A 403 is not a
    // failure to retry and reads as "denied".
    | { state: "error"; what: string; error: unknown; onRetry?: () => unknown }
    // The caller may not see this. `need` says what it takes, where the
    // page knows it.
    | { state: "denied"; what: string; need?: string; description?: ReactNode }
    // The host is away; what follows is what it reported until dataFrom.
    | { state: "offline"; lastSeen?: string; dataFrom?: string };

// StateView stands in for a page, panel or table that has no content to
// show, and says why. Offline is the exception: the old data stays, and
// this is a row above it.
export default function StateView(props: Props) {
    const t = useT();
    switch (props.state) {
        case "loading":
            if (props.error) {
                return <Failed what={props.what ?? t("common:state.this")} error={props.error} onRetry={props.onRetry} />;
            }
            return (
                <div
                    role="status"
                    className="flex items-center justify-center gap-2 p-8 text-sm text-text-muted"
                >
                    <Spinner />
                    {props.text ?? (props.what ? t("common:state.loading", { what: spaced(props.what) }) : t("common:state.loadingSomething"))}
                </div>
            );
        case "empty":
            return <Centered {...props} />;
        case "no-match":
            return (
                <Centered
                    title={t("common:state.noMatch", { what: spaced(props.what) })}
                    description={props.description ?? t("common:state.nothingFits")}
                    action={props.onClear && <Action label={t("common:state.clearFilters")} onClick={props.onClear} />}
                />
            );
        case "error":
            return <Failed {...props} />;
        case "denied":
            return <Denied {...props} />;
        case "offline":
            return (
                <Alert
                    className="border-border-strong"
                    icon={
                        <span className="flex h-5 items-center">
                            <StatusDot tone="neutral" />
                        </span>
                    }
                >
                    <strong className="font-medium text-text-primary">
                        {props.lastSeen ? (
                            <Trans k="common:state.offlineSince" parts={{ time: <RelativeTime value={props.lastSeen} /> }} />
                        ) : (
                            t("common:state.offline")
                        )}
                    </strong>{" "}
                    {props.dataFrom ? t("common:state.dataFrom", { time: props.dataFrom }) : t("common:state.lastReported")}
                </Alert>
            );
    }
}

function Failed({ what, error, onRetry }: { what: string; error: unknown; onRetry?: () => unknown }) {
    const t = useT();
    if (isForbidden(error)) return <Denied what={what} description={humanizeError(error)} />;
    return (
        <div role="alert">
            <Centered
                icon={<CircleAlert className="text-danger" />}
                title={t("common:state.failed", { what: spaced(what) })}
                description={humanizeError(error)}
                action={onRetry && <Action label={t("common:actions.retry")} onClick={onRetry} />}
            />
        </div>
    );
}

function Denied({ what, need, description }: { what: string; need?: string; description?: ReactNode }) {
    const t = useT();
    return (
        <Centered
            icon={<Lock />}
            title={need ?? t("common:state.denied", { what: spaced(what) })}
            description={
                description ?? t("common:state.deniedWhy", { what: spaced(what) })
            }
        />
    );
}

function Action({ label, onClick }: { label: string; onClick: () => unknown }) {
    return (
        <Button type="button" size="sm" variant="outline" onClick={() => onClick()}>
            {label}
        </Button>
    );
}

function Centered({ icon, title, description, action }: Message) {
    return (
        <div className="mx-auto flex max-w-md flex-col items-center gap-2 px-5 py-10 text-center text-sm [&>svg]:size-5 [&>svg:not([class*='text-'])]:text-text-muted">
            {icon}
            <div className="text-base font-semibold text-text-primary">{title}</div>
            {description && <div className="text-text-secondary">{description}</div>}
            {action && <div className="mt-2">{action}</div>}
        </div>
    );
}
