import { font, palette, radius, space } from "../../../layout/theme";

export default function ErrorBox({ text }: { text: string }) {
    return (
        <div
            style={{
                marginBottom: space[3],
                padding: `${space[3]} ${space[4]}`,
                border: `1px solid ${palette.danger}`,
                borderRadius: radius.md,
                color: palette.danger,
                fontSize: font.size.sm,
            }}
        >
            {text}
        </div>
    );
}
