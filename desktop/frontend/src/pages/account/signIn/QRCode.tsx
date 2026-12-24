import { encode } from "uqr";

// QRCode shows text to scan. Black on white in both themes, with the margin
// that scanners need.
export default function QRCode({ text, label }: { text: string; label: string }) {
    const { data, size } = encode(text, { border: 2 });
    const dark = data.flatMap((row, y) => row.flatMap((on, x) => (on ? [`M${x} ${y}h1v1h-1z`] : [])));
    return (
        <svg
            role="img"
            aria-label={label}
            viewBox={`0 0 ${size} ${size}`}
            shapeRendering="crispEdges"
            className="size-50 shrink-0 rounded-md"
        >
            <rect width={size} height={size} className="fill-qr-light" />
            <path d={dark.join("")} className="fill-qr-dark" />
        </svg>
    );
}
