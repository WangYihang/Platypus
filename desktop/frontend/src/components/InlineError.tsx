import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { humanizeError } from "@/lib/humanizeError";
import { useT } from "@/i18n";

interface Props {
    error: unknown;
    // What failed, as the start of a sentence: "Could not load tokens".
    what?: string;
    onRetry?: () => unknown;
    className?: string;
}

// InlineError reports a failed request next to what it affects, and is
// nothing while there is no error. When there is no content to show at
// all, use <StateView state="error"> instead.
export default function InlineError({ error, what, onRetry, className }: Props) {
    const t = useT();
    if (!error) return null;
    return (
        <Alert
            tone="danger"
            title={what}
            className={className}
            action={
                onRetry && (
                    <Button type="button" size="sm" variant="outline" onClick={() => onRetry()}>
                        {t("common:actions.retry")}
                    </Button>
                )
            }
        >
            {humanizeError(error)}
        </Alert>
    );
}
