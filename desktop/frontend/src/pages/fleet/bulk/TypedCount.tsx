import { useId } from "react";

import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import Trans from "@/i18n/Trans";

/** Whether a command may go to n hosts: more than one takes the number. */
export const countTyped = (n: number, typed: string) => n <= 1 || typed.trim() === String(n);

// TypedCount asks for the number of hosts before a command runs on more
// than one of them.
export default function TypedCount({ n, typed, onChange }: { n: number; typed: string; onChange: (typed: string) => void }) {
    const id = useId();
    if (n <= 1) return null;
    return (
        <div className="flex flex-col gap-1.5">
            <Label htmlFor={id}>
                <span>
                    <Trans k="hosts:bulk.typeCount" values={{ n }} parts={{ code: <span className="font-mono" /> }} />
                </span>
            </Label>
            <Input
                id={id}
                className="w-32"
                inputMode="numeric"
                autoComplete="off"
                value={typed}
                onChange={(e) => onChange(e.target.value)}
            />
        </div>
    );
}
