import { Alert } from "@/components/ui/alert";

/** Over the picture, which stays: the line may come back. */
export default function SilentNotice({ text }: { text: string }) {
    return (
        <div className="pointer-events-none absolute inset-x-4 top-4">
            <Alert tone="warning" className="bg-background">
                {text}
            </Alert>
        </div>
    );
}
