// FieldError is the inline message under a field of a form that keeps
// its state by hand (react-hook-form forms use <FormMessage />).
export default function FieldError({ show, message }: { show: boolean; message: string }) {
    if (!show) return null;
    return (
        <p role="alert" className="mt-1 text-sm text-destructive">
            {message}
        </p>
    );
}
