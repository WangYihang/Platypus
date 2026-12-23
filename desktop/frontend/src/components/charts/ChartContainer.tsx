import { ReactElement, useEffect, useState } from "react";
import { ResponsiveContainer } from "recharts";

interface Props {
    children: ReactElement;
    height?: number | `${number}%`;
    minHeight?: number;
}

/**
 * ChartContainer draws a chart only after the first layout. Before that ResponsiveContainer
 * measures -1 and warns.
 */
export default function ChartContainer({ children, height = "100%", minHeight = 0 }: Props) {
    const [isReady, setIsMounted] = useState(false);

    useEffect(() => {
        // Synchronising with the DOM. Recharts measures its container, which has no size until
        // after the first commit — a fact only an effect can observe.
        // oxlint-disable-next-line react/set-state-in-effect
        setIsMounted(true);
    }, []);

    if (!isReady) {
        return <div style={{ width: "100%", height, minHeight }} />;
    }

    return (
        <ResponsiveContainer width="100%" height={height} debounce={50}>
            {children}
        </ResponsiveContainer>
    );
}
