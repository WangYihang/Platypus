import { CircleAlert, Lock } from "lucide-react";
import type { ReactNode } from "react";

import StatusDot from "@/components/StatusDot";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { isForbidden } from "@/lib/deniedPermission";
import { humanizeError } from "@/lib/humanizeError";

interface Message {
    icon?: ReactNode;
    title: ReactNode;
    description?: ReactNode;
    action?: ReactNode;
}

type Props =
    // No answer yet. Pass the query's error as well and the spinner gives
    // way to it. `what` completes "Loading …" and "Could not load …".
    | { state: "loading"; what?: string; error?: unknown; onRetry?: () => unknown }
    // There is nothing yet.
    | ({ state: "empty" } & Message)
    // There is something, but the search and filters hide all of it.
    | { state: "no-match"; what: string; description?: string; onClear?: () => void }
    // The request failed and there is nothing to show. A 403 is not a
    // failure to retry and reads as "denied".
    | { state: "error"; what: string; error: unknown; onRetry?: () => unknown }
    // The caller's role does not reach this. `role` is the one that does,
    // where the page knows it.
    | { state: "denied"; what: string; role?: string; description?: ReactNode }
    // The host is away; what follows is what it reported until dataFrom.
    | { state: "offline"; lastSeen?: string; dataFrom?: string };

// StateView stands in for a page, panel or table that has no content to
// show, and says why. Offline is the exception: the old data stays, and
// this is a row above it.
export default function StateView(props: Props) {
    switch (props.state) {
        case "loading":
            if (props.error) {
                return <Failed what={props.what ?? "this"} error={props.error} onRetry={props.onRetry} />;
            }
            return (
                <div
                    role="status"
                    className="flex items-center justify-center gap-2 p-8 text-sm text-text-muted"
                >
                    <Spinner />
                    {props.what ? `Loading ${props.what}…` : "Loading…"}
                </div>
            );
        case "empty":
            return <Centered {...props} />;
        case "no-match":
            return (
                <Centered
                    title={`No ${props.what} match`}
                    description={props.description ?? "Nothing fits the current search and filters."}
                    action={props.onClear && <Action label="Clear filters" onClick={props.onClear} />}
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
                        Offline{props.lastSeen ? `, last seen ${props.lastSeen}` : ""}.
                    </strong>{" "}
                    {props.dataFrom ? `Showing data from ${props.dataFrom}.` : "Showing what the host last reported."}
                </Alert>
            );
    }
}

function Failed({ what, error, onRetry }: { what: string; error: unknown; onRetry?: () => unknown }) {
    if (isForbidden(error)) return <Denied what={what} description={humanizeError(error)} />;
    return (
        <div role="alert">
            <Centered
                icon={<CircleAlert className="text-danger" />}
                title={`Could not load ${what}`}
                description={humanizeError(error)}
                action={onRetry && <Action label="Retry" onClick={onRetry} />}
            />
        </div>
    );
}

function Denied({ what, role, description }: { what: string; role?: string; description?: ReactNode }) {
    return (
        <Centered
            icon={<Lock />}
            title={role ? `You need the ${role} role` : `You cannot see ${what}`}
            description={
                description ?? `Your role does not give access to ${what}. An admin can change it.`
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
