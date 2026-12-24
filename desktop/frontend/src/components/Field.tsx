import { cloneElement, isValidElement, useId, type ReactElement, type ReactNode } from "react";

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
    const id = useId();
    const described = [error && `${id}-error`, hint && `${id}-hint`].filter(Boolean).join(" ");
    // A screen reader reads the hint and the error with the input.
    const input = described && isValidElement(children)
        ? cloneElement(children as ReactElement<{ "aria-describedby"?: string }>, { "aria-describedby": described })
        : children;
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
                {input}
            </label>
            {hint && <div id={`${id}-hint`} className="text-xs text-text-muted">{hint}</div>}
            {error && (
                <div id={`${id}-error`} role="alert" className="text-xs text-danger">
                    {error}
                </div>
            )}
        </div>
    );
}
