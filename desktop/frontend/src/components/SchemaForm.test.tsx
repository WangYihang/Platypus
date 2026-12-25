import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import SchemaForm, { JSONSchema } from "./SchemaForm";

// Harness wraps SchemaForm in a stateful parent so userEvent.type
// produces the realistic per-keystroke behaviour (each keystroke
// updates the value, the form re-renders with the latest input).
// Without this the form is "controlled but not updated" and edits
// silently reset between events.
function Harness({
    schema,
    initialValue,
    secretFields,
    onChange,
}: {
    schema: JSONSchema;
    initialValue: Record<string, unknown>;
    secretFields: string[];
    onChange?: (v: Record<string, unknown>) => void;
}) {
    const [v, setV] = useState(initialValue);
    return (
        <SchemaForm
            schema={schema}
            value={v}
            onChange={(next) => {
                setV(next);
                onChange?.(next);
            }}
            secretFields={secretFields}
        />
    );
}

// A form from a JSON Schema: labels, defaults, required and secret fields. Deeper objects
// are edited as JSON.

describe("<SchemaForm>", () => {
    it("renders string + boolean leaves with descriptions and defaults", () => {
        const onChange = vi.fn();
        render(
            <SchemaForm
                schema={{
                    type: "object",
                    properties: {
                        greeting: {
                            type: "string",
                            description: "Word prefixed before the name",
                            default: "Hello",
                        },
                        shout: {
                            type: "boolean",
                            description: "Uppercase the entire greeting",
                            default: false,
                        },
                    },
                }}
                value={{ greeting: "Hello", shout: false }}
                onChange={onChange}
                secretFields={[]}
            />,
        );
        // Label comes from `description:`.
        expect(screen.getByLabelText(/Word prefixed/)).toHaveValue("Hello");
        // Boolean rendered as a checkbox.
        const shout = screen.getByLabelText(/Uppercase the entire greeting/);
        expect(shout).not.toBeChecked();
    });

    it("falls back to the property name when description is absent", () => {
        render(
            <SchemaForm
                schema={{
                    type: "object",
                    properties: {
                        port: { type: "integer", default: 514 },
                    },
                }}
                value={{ port: 514 }}
                onChange={vi.fn()}
                secretFields={[]}
            />,
        );
        // Property name acts as the visible label when `description`
        // is missing — the schema validator already requires unique
        // names, so this is a stable fallback.
        expect(screen.getByLabelText(/^port$/i)).toBeInTheDocument();
    });

    it("calls onChange with the merged value when a field edits", async () => {
        const onChange = vi.fn();
        const user = userEvent.setup();
        render(
            <Harness
                schema={{
                    type: "object",
                    properties: {
                        greeting: { type: "string", default: "Hi" },
                        shout: { type: "boolean", default: false },
                    },
                }}
                initialValue={{ greeting: "Hi", shout: false }}
                secretFields={[]}
                onChange={onChange}
            />,
        );
        const input = screen.getByLabelText(/^greeting$/i);
        await user.clear(input);
        await user.type(input, "Howdy");
        // Latest call carries the full merged value — important
        // for the parent's controlled pattern (it just stores
        // the latest value and re-renders).
        const last = onChange.mock.lastCall?.[0];
        expect(last.greeting).toBe("Howdy");
        expect(last.shout).toBe(false);
    });

    it("flags required fields in the rendered label", () => {
        render(
            <SchemaForm
                schema={{
                    type: "object",
                    required: ["destination"],
                    properties: {
                        destination: { type: "string" },
                        tls: { type: "boolean", default: true },
                    },
                }}
                value={{}}
                onChange={vi.fn()}
                secretFields={[]}
            />,
        );
        // Required indicator (the canonical asterisk) appears on
        // the required field; non-required fields don't get it.
        const required = screen.getByTestId("schema-form-field-destination");
        expect(required.textContent).toContain("*");
        const optional = screen.getByTestId("schema-form-field-tls");
        expect(optional.textContent).not.toContain("*");
    });

    it("masks a secret-marked field and says that it is stored in clear", () => {
        render(
            <SchemaForm
                schema={{ type: "object", properties: { token: { type: "string" }, name: { type: "string" } } }}
                value={{}}
                onChange={vi.fn()}
                secretFields={["/token"]}
            />,
        );
        expect(screen.getByLabelText("token")).toHaveAttribute("type", "password");
        expect(screen.getByLabelText("name")).toHaveAttribute("type", "text");
        expect(screen.getAllByText(/stored and shown in clear/i)).toHaveLength(1);
    });

    it("renders array-of-strings as a dynamic list with add/remove", async () => {
        const onChange = vi.fn();
        render(
            <SchemaForm
                schema={{
                    type: "object",
                    properties: {
                        tags: {
                            type: "array",
                            items: { type: "string" },
                        },
                    },
                }}
                value={{ tags: ["alpha"] }}
                onChange={onChange}
                secretFields={[]}
            />,
        );
        // Existing item rendered.
        expect(screen.getByDisplayValue("alpha")).toBeInTheDocument();
        // Add a new item; onChange's last value is the appended array.
        fireEvent.click(screen.getByTestId("schema-form-add-tags"));
        const last = onChange.mock.lastCall?.[0];
        expect(last.tags).toEqual(["alpha", ""]);
    });

    it("renders a raw JSON fallback when the schema is too complex", () => {
        // oneOf / $ref / nested allOf are out of scope for the
        // structured renderer; the form should fall back to a raw
        // JSON textarea so operators can still edit the config
        // (with on-blur validation handled by the parent).
        render(
            <SchemaForm
                schema={{
                    type: "object",
                    oneOf: [
                        {
                            properties: { mode: { const: "s3" } },
                        },
                        {
                            properties: { mode: { const: "gcs" } },
                        },
                    ],
                }}
                value={{ mode: "s3" }}
                onChange={vi.fn()}
                secretFields={[]}
            />,
        );
        expect(screen.getByTestId("schema-form-raw-json")).toBeInTheDocument();
    });

    it("keeps text that is no JSON, and puts a secret below it where its path says", () => {
        const onChange = vi.fn();
        function Raw() {
            const [v, setV] = useState<Record<string, unknown>>({ mail: { user: "a" } });
            return (
                <SchemaForm
                    schema={{ type: "object", properties: { mail: { type: "object", properties: {} } } }}
                    value={v}
                    onChange={(next) => {
                        setV(next);
                        onChange(next);
                    }}
                    secretFields={["/mail/pass~1word"]}
                    secretInput={({ onChange: choose }) => <button onClick={() => choose("chosen")}>choose</button>}
                />
            );
        }
        render(<Raw />);
        const raw = screen.getByTestId<HTMLTextAreaElement>("schema-form-raw-json");
        fireEvent.change(raw, { target: { value: "{" } });
        expect(raw).toHaveValue("{");
        expect(raw.validity.valid).toBe(false);
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.change(raw, { target: { value: '{"mail":{"user":"b"}}' } });
        expect(raw.validity.valid).toBe(true);
        fireEvent.click(screen.getByText("choose"));
        expect(onChange).toHaveBeenLastCalledWith({ mail: { user: "b", "pass/word": "chosen" } });
        expect(raw.value).toContain("chosen");
    });
});
