import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import Field from "./Field";
import { Input } from "./ui/input";

it("links the hint and the error to the input", () => {
    const { rerender } = render(<Field label="Code" hint="Six digits"><Input /></Field>);
    expect(screen.getByLabelText("Code")).toHaveAccessibleDescription("Six digits");
    rerender(<Field label="Code" hint="Six digits" error="Wrong code"><Input /></Field>);
    expect(screen.getByLabelText("Code")).toHaveAccessibleDescription("Wrong code Six digits");
    rerender(<Field label="Code"><Input /></Field>);
    expect(screen.getByLabelText("Code")).not.toHaveAttribute("aria-describedby");
});
