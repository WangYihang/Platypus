package plugin

import (
	"context"

	"github.com/tetratelabs/wazero"
)

// check makes an instance of a new plugin and frees it, so that a
// malformed wasm is found when it is installed, not at the first call. It
// uses wazero's interpreter, which reads and validates the module as the
// compiler does but makes no machine code: a new agent gets all its
// plugins at once, and compiling them only for this took it 4 s.
func (l *loaded) check(ctx context.Context) error {
	compiled, err := l.compile(ctx, wazero.NewRuntimeConfigInterpreter())
	if err != nil {
		return err
	}
	defer func() { _ = compiled.Close(ctx) }()
	inst, err := l.instantiate(ctx, compiled)
	if err != nil {
		return err
	}
	inst.close(ctx)
	return nil
}
