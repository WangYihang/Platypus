import Mono from "../../components/Mono";
import { font, palette, space } from "../../layout/theme";
import { Checkbox } from "@/components/ui/checkbox";

interface Props {
    label: string;
    options: readonly string[];
    selected: Set<string>;
    onToggle: (s: string) => void;
}

export default function ScopeGroup({ label, options, selected, onToggle }: Props) {
    return (
        <div>
            <div
                style={{
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                    marginBottom: space[1],
                    textTransform: "uppercase",
                    letterSpacing: 0.5,
                }}
            >
                {label}
            </div>
            <div
                style={{
                    display: "grid",
                    gridTemplateColumns: "repeat(2, minmax(0, 1fr))",
                    gap: space[2],
                }}
            >
                {options.map((s) => (
                    <label
                        key={s}
                        htmlFor={`scope-${s}`}
                        style={{
                            display: "inline-flex",
                            alignItems: "center",
                            gap: space[2],
                            fontSize: font.size.sm,
                            color: palette.textPrimary,
                            cursor: "pointer",
                        }}
                    >
                        <Checkbox
                            id={`scope-${s}`}
                            checked={selected.has(s)}
                            onCheckedChange={() => onToggle(s)}
                        />
                        <Mono>{s}</Mono>
                    </label>
                ))}
            </div>
        </div>
    );
}
