import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";

import { Badge } from "./Badge";
import { radius, tones } from "../../../../layout/theme";

describe("<Badge>", () => {
    it("maps tone to the shared text and tint pair", () => {
        render(<Badge tone="success">running</Badge>);
        const el = screen.getByText("running");
        expect(el.getAttribute("data-tone")).toBe("success");
        expect(el.style.color).toBe(tones.success.fg);
        expect(el.style.background).toBe(tones.success.bg);
    });

    it("shape=\"pill\" is fully round (default); shape=\"tag\" has a small radius", () => {
        const { rerender } = render(<Badge tone="muted">x</Badge>);
        expect(screen.getByText("x").style.borderRadius).toBe(radius.pill);

        rerender(
            <Badge tone="muted" shape="tag">
                x
            </Badge>,
        );
        expect(screen.getByText("x").style.borderRadius).toBe(radius.sm);
    });

    it("renders children verbatim (allows ReactNode, not just string)", () => {
        render(
            <Badge tone="warning">
                <span data-testid="inner">7</span>
            </Badge>,
        );
        expect(screen.getByTestId("inner")).toHaveTextContent("7");
    });
});
