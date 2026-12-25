import dayjs from "dayjs";

import { Input } from "@/components/ui/input";

const written = (ms: number) => dayjs(ms).format("YYYY-MM-DDTHH:mm");

interface Props {
    label: string;
    value: number;
    min: number;
    max?: number;
    onChange: (ms: number) => void;
}

// TimeInput is a moment by the clock of the browser. What is not between
// min and max the browser refuses when the form is sent.
export default function TimeInput({ label, value, min, max, onChange }: Props) {
    return (
        <Input
            type="datetime-local"
            aria-label={label}
            required
            className="w-64"
            defaultValue={written(value)}
            min={written(min)}
            max={max === undefined ? undefined : written(max)}
            onChange={(e) => {
                const ms = dayjs(e.target.value).valueOf();
                if (!Number.isNaN(ms)) onChange(ms);
            }}
        />
    );
}
