import type { ReactNode } from "react";

interface Props {
    label: ReactNode;
    hint?: ReactNode;
    error?: ReactNode;
    required?: boolean;
    // One input. It is inside the <label>, so it needs no id.
    children: ReactNode;
}

// Field is a labelled input for forms that keep plain state. Forms on
// react-hook-form use FormField from ui/form.
export default function Field({ label, hint, error, required = false, children }: Props) {
    return (
        <div className="grid gap-1.5">
            <label className="grid gap-1.5 text-sm font-medium">
                <span>
                    {label}
                    {required && (
                        <span className="text-danger" aria-hidden>
                            {" "}*
                        </span>
                    )}
                </span>
                {children}
            </label>
            {hint && <div className="text-xs text-text-muted">{hint}</div>}
            {error && (
                <div role="alert" className="text-xs text-danger">
                    {error}
                </div>
            )}
        </div>
    );
}
