package plugin

import "context"

// ExecOutput keeps what a command writes for the agent itself. Through the
// plugin it would become text, and have to fit into the plugin's memory.
type ExecOutput struct {
	Stdout, Stderr Head
}

// Head keeps the first Limit bytes that are written to it.
type Head struct {
	Limit int
	Bytes []byte
	// Truncated: there was more.
	Truncated bool
}

// Write takes everything: a command goes on when nobody keeps its output.
func (h *Head) Write(p []byte) (int, error) {
	keep := min(len(p), h.Limit-len(h.Bytes))
	h.Bytes = append(h.Bytes, p[:keep]...)
	h.Truncated = h.Truncated || keep < len(p)
	return len(p), nil
}

// Text is what was kept, as UTF-8, and not longer than Limit either.
func (h *Head) Text() []byte {
	text := outputText(h.Bytes)
	if len(text) > h.Limit {
		text, h.Truncated = text[:h.Limit], true
	}
	return []byte(text)
}

type execOutputKey struct{}

// KeepExecOutput makes host_exec write the output of commands to out, and
// leave it out of its answer to the plugin.
func KeepExecOutput(ctx context.Context, out *ExecOutput) context.Context {
	return context.WithValue(ctx, execOutputKey{}, out)
}
