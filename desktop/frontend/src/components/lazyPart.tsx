import {
    Component,
    type ComponentType,
    type LazyExoticComponent,
    type ReactNode,
    lazy,
    useEffect,
    useState,
} from "react";

import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import {
    canReload,
    isMissingCode,
    loadCode,
    mayComeBack,
    reloadForCode,
    reloadWould,
    serverAnswers,
} from "@/lib/staleCode";
import { useTerminals } from "@/terminal/terminals";

const TITLE = "Part of the page could not be loaded";

// lazyPart is React's lazy for a part whose code may be missing: the rest
// of the page, and with it the open terminals, then stays. frame is what
// the message goes into where the part's own place would not do.
export function lazyPart<P extends object>(
    load: () => Promise<{ default: ComponentType<P> }>,
    frame: (missing: ReactNode, props: P) => ReactNode = (missing) => missing,
): (props: P) => ReactNode {
    const fresh = () => lazy(() => loadCode(load)) as LazyExoticComponent<ComponentType<P>>;
    // lazy keeps a failure for good, so another try takes a new one.
    let current = fresh();
    return function LazyPart(props: P) {
        const [Part, setPart] = useState(() => current);
        const again = () => {
            if (current === Part) current = fresh();
            setPart(() => current);
        };
        return (
            <CodeBoundary
                key={partKey(Part)}
                missing={(error) => frame(<MissingPart onRetry={mayComeBack(error) ? again : undefined} />, props)}
            >
                <Part {...props} />
            </CodeBoundary>
        );
    };
}

const keys = new WeakMap<object, number>();
let nextKey = 0;

// Another try gets a boundary of its own, without the old error.
function partKey(part: object) {
    if (!keys.has(part)) keys.set(part, nextKey++);
    return keys.get(part);
}

/** The frame of a part that is a dialog. */
export const missingInDialog = (
    missing: ReactNode,
    { open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void },
) => (
    <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent aria-describedby={undefined}>
            <DialogTitle className="sr-only">{TITLE}</DialogTitle>
            {missing}
        </DialogContent>
    </Dialog>
);

class CodeBoundary extends Component<
    { missing: (error: unknown) => ReactNode; children: ReactNode },
    { error?: unknown }
> {
    state: { error?: unknown } = {};

    static getDerivedStateFromError(error: unknown) {
        return { error };
    }

    render() {
        const { error } = this.state;
        if (error === undefined) return this.props.children;
        // Any other error is the page's.
        if (!isMissingCode(error)) throw error;
        return this.props.missing(error);
    }
}

// MissingPart loads the page again where that costs the user nothing, and
// else says what it would cost.
function MissingPart({ onRetry }: { onRetry?: () => void }) {
    const terminals = useTerminals((s) => s.shells.length);
    const [waiting, setWaiting] = useState(() => canReload() && !reloadWould(terminals));
    useEffect(() => {
        if (!waiting) return;
        let gone = false;
        void serverAnswers().then((answers) => {
            if (gone) return;
            // Work may have begun in the meantime.
            if (answers && !reloadWould(useTerminals.getState().shells.length)) reloadForCode();
            else setWaiting(false);
        });
        return () => {
            gone = true;
        };
    }, [waiting]);
    if (waiting) return <StateView state="loading" />;
    const cost = reloadWould(terminals);
    return (
        <div role="alert">
            <StateView
                state="empty"
                title={TITLE}
                description={`The server cannot be reached, or it was updated a moment ago.${cost ? ` Reloading the page ${cost}.` : ""}`}
                action={
                    <div className="flex gap-2">
                        {onRetry && (
                            <Button size="sm" variant="outline" onClick={onRetry}>
                                Try again
                            </Button>
                        )}
                        <Button size="sm" variant="outline" onClick={() => window.location.reload()}>
                            Reload page
                        </Button>
                    </div>
                }
            />
        </div>
    );
}
