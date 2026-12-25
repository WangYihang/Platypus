import { Component, type ReactNode } from "react";

interface Props {
    /** In place of children that cannot be drawn. */
    instead: (error: unknown, retry: () => void) => ReactNode;
    children: ReactNode;
}

/** A history that cannot be drawn must not take the topology of now with it. */
export default class PastBoundary extends Component<Props, { error?: unknown }> {
    override state: { error?: unknown } = {};

    static getDerivedStateFromError(error: unknown) {
        return { error };
    }

    override render() {
        const { error } = this.state;
        return error === undefined ? this.props.children : this.props.instead(error, () => this.setState({ error: undefined }));
    }
}
