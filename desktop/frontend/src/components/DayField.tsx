import { Input } from "@/components/ui/input";

interface Props {
    label: string;
    /** YYYY-MM-DD, or "" for any. */
    value: string;
    onChange: (day: string) => void;
    /** The day of the browser, not in UTC. */
    local?: boolean;
}

// DayField is one end of a time range beside other filters. A date field
// has no placeholder, so its label is shown before it.
export default function DayField({ label, value, onChange, local = false }: Props) {
    return (
        <label title={local ? label : `${label}, in UTC`} className="flex items-center gap-2 text-sm text-text-secondary">
            {label}
            <Input type="date" value={value} onChange={(e) => onChange(e.target.value)} className="h-8 w-36" />
        </label>
    );
}
