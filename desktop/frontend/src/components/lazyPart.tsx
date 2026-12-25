import {
    Component,
    type ComponentType,
    type LazyExoticComponent,
    type ReactNode,
    Suspense,
    lazy,
    useEffect,
    useState,
} from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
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
import { useT } from "@/i18n";


// lazyPart is React's lazy for a part whose code may be missing: the rest
// of the page, and with it the open terminals, then stays. The message is
// in the part's place, or a dialog for a part that is one.
export function lazyPart<P extends object>(
    load: () => Promise<{ default: ComponentType<P> }>,
    dialog?: (props: P) => DialogState,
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
                missing={(error) => (
                    <MissingPart onRetry={mayComeBack(error) ? again : undefined} dialog={dialog?.(props)} />
                )}
            >
                <Part {...props} />
            </CodeBoundary>
        );
    };
}

/** A lazy part that has nothing in its place while its code loads. */
export const withoutSpinner = <P extends object>(Part: (props: P) => ReactNode) =>
    function Quiet(props: P) {
        return (
            <Suspense fallback={null}>
                <Part {...props} />
            </Suspense>
        );
    };

/** A dialog that is there only while it is open. */
export const lazyDialog = <P extends { onClose: () => void }>(load: () => Promise<{ default: ComponentType<P> }>) =>
    withoutSpinner(lazyPart(load, ({ onClose }) => ({ open: true, onOpenChange: (open) => !open && onClose() })));

const keys = new WeakMap<object, number>();
let nextKey = 0;

// Another try gets a boundary of its own, without the old error.
function partKey(part: object) {
    if (!keys.has(part)) keys.set(part, nextKey++);
    return keys.get(part);
}

interface DialogState {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

/** For a part that is a dialog. */
export const asDialog = ({ open, onOpenChange }: DialogState): DialogState => ({ open, onOpenChange });

class CodeBoundary extends Component<
    { missing: (error: unknown) => ReactNode; children: ReactNode },
    { error?: unknown }
> {
    override state: { error?: unknown } = {};

    static getDerivedStateFromError(error: unknown) {
        return { error };
    }

    override render() {
        const { error } = this.state;
        if (error === undefined) return this.props.children;
        // Any other error is the page's.
        if (!isMissingCode(error)) throw error;
        return this.props.missing(error);
    }
}

// MissingPart loads the page again where that costs the user nothing, and
// else says what it would cost.
function MissingPart({ onRetry, dialog }: { onRetry?: () => void; dialog?: DialogState }) {
    const t = useT();
    const terminals = useTerminals((s) => s.shells.length);
    const [waiting, setWaiting] = useState(() => dialog?.open !== false && canReload() && !reloadWould(terminals));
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
    if (waiting) return dialog ? null : <StateView state="loading" />;
    const cost = reloadWould(terminals);
    const title = t("common:missingPart.title");
    const why = cost ? t("common:missingPart.whyAndCost", { cost }) : t("common:missingPart.why");
    if (dialog) {
        return (
            <ConfirmDialog
                open={dialog.open}
                onOpenChange={(open) => {
                    dialog.onOpenChange(open);
                    // For the next time it is opened.
                    if (!open) onRetry?.();
                }}
                title={title}
                description={why}
                confirmLabel={t("common:missingPart.reload")}
                onConfirm={() => window.location.reload()}
            />
        );
    }
    return (
        <div role="alert">
            <StateView
                state="empty"
                title={title}
                description={why}
                action={
                    <div className="flex gap-2">
                        {onRetry && (
                            <Button size="sm" variant="outline" onClick={onRetry}>
                                {t("common:missingPart.again")}
                            </Button>
                        )}
                        <Button size="sm" variant="outline" onClick={() => window.location.reload()}>
                            {t("common:missingPart.reload")}
                        </Button>
                    </div>
                }
            />
        </div>
    );
}
