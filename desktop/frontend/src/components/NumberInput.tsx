import type { ComponentProps } from "react";

import { Input } from "@/components/ui/input";

interface Props extends Omit<ComponentProps<typeof Input>, "value" | "onChange" | "type"> {
    value: number | undefined;
    onChange: (value: number | undefined) => void;
}

// NumberInput is an optional number: an empty input is undefined, not 0.
export default function NumberInput({ value, onChange, ...props }: Props) {
    return (
        <Input
            type="number"
            inputMode="numeric"
            value={value ?? ""}
            onChange={(e) => onChange(e.target.value === "" ? undefined : Number(e.target.value))}
            {...props}
        />
    );
}
