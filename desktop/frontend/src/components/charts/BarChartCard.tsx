import { ReactNode } from "react";
import {
    Bar,
    BarChart,
    CartesianGrid,
    Tooltip,
    XAxis,
    YAxis,
} from "recharts";

import Card from "../Card";
import ChartContainer from "./ChartContainer";
import { font, palette, radius, space } from "../../layout/theme";
import StateView from "@/components/StateView";

export interface BarPoint {
    label: string;
    value: number;
}

interface Props {
    title: ReactNode;
    seriesLabel?: ReactNode;
    data: BarPoint[];
    color?: string;
    height?: number;
}

// BarChartCard renders a horizontal bar chart inside our Card primitive.
// Used on ProjectOverview for "top hosts by session count" and similar
// rank views. Pass `seriesLabel` to render an inline coloured-dot
// legend above the bars — mirrors LineChartCard's contract.
export default function BarChartCard({
    title,
    seriesLabel,
    data,
    color = palette.textPrimary,
    height = 220,
}: Props) {
    return (
        <Card header={title}>
            {seriesLabel && (
                <div
                    data-testid="chart-legend"
                    style={{
                        display: "inline-flex",
                        alignItems: "center",
                        gap: 6,
                        marginBottom: space[2],
                        color: palette.textSecondary,
                        fontSize: font.size.xs,
                    }}
                >
                    <span
                        aria-hidden
                        style={{
                            display: "inline-block",
                            width: 8,
                            height: 8,
                            borderRadius: radius.pill,
                            background: color,
                        }}
                    />
                    <span>{seriesLabel}</span>
                </div>
            )}
            {data.length === 0 ? (
                <div style={{ height }}>
                    <StateView state="empty" title="No data" description="Nothing to rank yet." />
                </div>
            ) : (
                <div style={{ width: "100%", height }}>
                    <ChartContainer height={height}>
                        <BarChart
                            data={data}
                            layout="vertical"
                            margin={{ top: 4, right: 8, bottom: 0, left: 0 }}
                        >
                            <CartesianGrid
                                stroke={palette.border}
                                strokeDasharray="3 3"
                                horizontal={false}
                            />
                            <XAxis
                                type="number"
                                stroke={palette.textMuted}
                                tick={{ fill: palette.textMuted, fontSize: font.size.xs }}
                                tickLine={false}
                                axisLine={{ stroke: palette.border }}
                                allowDecimals={false}
                            />
                            <YAxis
                                type="category"
                                dataKey="label"
                                stroke={palette.textMuted}
                                tick={{ fill: palette.textMuted, fontSize: font.size.xs }}
                                tickLine={false}
                                axisLine={false}
                                width={120}
                            />
                            <Tooltip
                                contentStyle={{
                                    background: palette.surface,
                                    border: `1px solid ${palette.borderStrong}`,
                                    borderRadius: radius.md,
                                    color: palette.textPrimary,
                                    fontSize: font.size.xs,
                                }}
                                cursor={{ fill: palette.surfaceHover }}
                            />
                            <Bar dataKey="value" fill={color} radius={[0, 3, 3, 0]} />
                        </BarChart>
                    </ChartContainer>
                </div>
            )}
        </Card>
    );
}
