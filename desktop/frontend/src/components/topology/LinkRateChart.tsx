import { Line, LineChart, XAxis, YAxis } from "recharts";

import ChartContainer from "@/components/charts/ChartContainer";
import { palette } from "@/layout/theme";
import type { LinkHistoryPoint } from "@/lib/api";

// LinkRateChart is the bytes per second over a link, both ways together.
export default function LinkRateChart({ history }: { history: LinkHistoryPoint[] }) {
    return (
        <ChartContainer height="100%">
            <LineChart
                data={history.map((p, i) => {
                    if (i === 0) return { t: p.at, rate: 0 };
                    const prev = history[i - 1];
                    const dt = Math.max(1, (new Date(p.at).getTime() - new Date(prev.at).getTime()) / 1000);
                    const delta = Math.max(0, (p.bytes_in + p.bytes_out) - (prev.bytes_in + prev.bytes_out));
                    return { t: p.at, rate: delta / dt };
                })}
                margin={{ top: 5, right: 5, bottom: 5, left: 5 }}
            >
                <XAxis dataKey="t" hide />
                <YAxis hide />
                <Line
                    type="monotone"
                    dataKey="rate"
                    stroke={palette.info}
                    strokeWidth={1.5}
                    dot={false}
                    isAnimationActive={false}
                />
            </LineChart>
        </ChartContainer>
    );
}
