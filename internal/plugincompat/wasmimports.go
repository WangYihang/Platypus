// Package plugincompat decides whether an agent can run a given plugin
// build (#406).
//
// A wasm plugin's host imports are resolved when the agent loads it, so
// a plugin built against a host function the agent does not register
// fails to load. The agent therefore advertises what it supports
// (Advertisement), the server reads what a plugin needs from the
// plugin's import section (ParseImports / RequirementsOf), and every
// path that puts a plugin on an agent checks the two against each
// other (Check) before it sends anything.
//
// The package is dependency-free (stdlib only) so that the agent, the
// storage layer and the API layer can all import it.
package plugincompat

import (
	"bytes"
	"errors"
	"fmt"
)

// ImportKind is the kind of entity a wasm import brings in.
type ImportKind byte

// Import kinds, as encoded in the wasm binary format (importdesc).
const (
	ImportFunc   ImportKind = 0x00
	ImportTable  ImportKind = 0x01
	ImportMemory ImportKind = 0x02
	ImportGlobal ImportKind = 0x03
	ImportTag    ImportKind = 0x04 // exception-handling proposal
)

func (k ImportKind) String() string {
	switch k {
	case ImportFunc:
		return "func"
	case ImportTable:
		return "table"
	case ImportMemory:
		return "memory"
	case ImportGlobal:
		return "global"
	case ImportTag:
		return "tag"
	}
	return fmt.Sprintf("kind(0x%02x)", byte(k))
}

// Import is one entry of a wasm module's import section.
type Import struct {
	Module string
	Name   string
	Kind   ImportKind
}

var wasmMagic = []byte{0x00, 0x61, 0x73, 0x6d}

const (
	sectionImport = 2
	// maxImports bounds the import vector so a hostile length prefix
	// cannot make us allocate a huge slice up front.
	maxImports = 100_000
)

// ErrNotWasm is returned when the input does not start with the wasm
// magic number and version 1.
var ErrNotWasm = errors.New("plugincompat: not a wasm module")

// ParseImports returns the import section of a wasm binary module. It
// walks only section headers until it finds the import section (id 2),
// so it does not validate or decode the rest of the module. A module
// without an import section returns (nil, nil).
func ParseImports(wasm []byte) ([]Import, error) {
	if len(wasm) < 8 || !bytes.Equal(wasm[:4], wasmMagic) {
		return nil, ErrNotWasm
	}
	if wasm[4] != 1 || wasm[5] != 0 || wasm[6] != 0 || wasm[7] != 0 {
		return nil, fmt.Errorf("%w: unsupported binary version % x", ErrNotWasm, wasm[4:8])
	}
	r := &reader{b: wasm, off: 8}
	for !r.eof() {
		id, err := r.byte()
		if err != nil {
			return nil, err
		}
		size, err := r.u32()
		if err != nil {
			return nil, fmt.Errorf("section %d size: %w", id, err)
		}
		body, err := r.bytes(int(size))
		if err != nil {
			return nil, fmt.Errorf("section %d: %w", id, err)
		}
		if id == sectionImport {
			return parseImportSection(body)
		}
	}
	return nil, nil
}

func parseImportSection(body []byte) ([]Import, error) {
	r := &reader{b: body}
	n, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("import count: %w", err)
	}
	if n > maxImports {
		return nil, fmt.Errorf("import count %d exceeds limit", n)
	}
	out := make([]Import, 0, n)
	for i := uint32(0); i < n; i++ {
		mod, err := r.name()
		if err != nil {
			return nil, fmt.Errorf("import %d module: %w", i, err)
		}
		name, err := r.name()
		if err != nil {
			return nil, fmt.Errorf("import %d name: %w", i, err)
		}
		kb, err := r.byte()
		if err != nil {
			return nil, fmt.Errorf("import %d kind: %w", i, err)
		}
		kind := ImportKind(kb)
		if err := r.skipImportDesc(kind); err != nil {
			return nil, fmt.Errorf("import %d (%s.%s): %w", i, mod, name, err)
		}
		out = append(out, Import{Module: mod, Name: name, Kind: kind})
	}
	return out, nil
}

type reader struct {
	b   []byte
	off int
}

var errTruncated = errors.New("plugincompat: truncated wasm")

func (r *reader) eof() bool { return r.off >= len(r.b) }

func (r *reader) byte() (byte, error) {
	if r.off >= len(r.b) {
		return 0, errTruncated
	}
	c := r.b[r.off]
	r.off++
	return c, nil
}

func (r *reader) bytes(n int) ([]byte, error) {
	if n < 0 || n > len(r.b)-r.off {
		return nil, errTruncated
	}
	out := r.b[r.off : r.off+n]
	r.off += n
	return out, nil
}

// uleb reads an unsigned LEB128 value of at most maxBits bits.
func (r *reader) uleb(maxBits uint) (uint64, error) {
	var v uint64
	var shift uint
	for {
		c, err := r.byte()
		if err != nil {
			return 0, err
		}
		if shift >= maxBits {
			return 0, errors.New("plugincompat: LEB128 overflow")
		}
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			if maxBits < 64 && v>>maxBits != 0 {
				return 0, errors.New("plugincompat: LEB128 overflow")
			}
			return v, nil
		}
		shift += 7
	}
}

func (r *reader) u32() (uint32, error) {
	v, err := r.uleb(32)
	return uint32(v), err
}

func (r *reader) name() (string, error) {
	n, err := r.u32()
	if err != nil {
		return "", err
	}
	b, err := r.bytes(int(n))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// limits skips a table/memory limits record. The flag byte's bit 0
// says a maximum follows; bit 1 is "shared" (threads) and bit 2 is
// memory64, whose bounds are u64.
func (r *reader) limits() error {
	flags, err := r.byte()
	if err != nil {
		return err
	}
	if flags > 0x07 {
		return fmt.Errorf("plugincompat: bad limits flags 0x%02x", flags)
	}
	bits := uint(32)
	if flags&0x04 != 0 {
		bits = 64
	}
	if _, err := r.uleb(bits); err != nil {
		return err
	}
	if flags&0x01 != 0 {
		if _, err := r.uleb(bits); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) skipImportDesc(kind ImportKind) error {
	switch kind {
	case ImportFunc:
		_, err := r.u32() // type index
		return err
	case ImportTable:
		if _, err := r.byte(); err != nil { // reftype
			return err
		}
		return r.limits()
	case ImportMemory:
		return r.limits()
	case ImportGlobal:
		if _, err := r.byte(); err != nil { // valtype
			return err
		}
		_, err := r.byte() // mutability
		return err
	case ImportTag:
		if _, err := r.byte(); err != nil { // attribute
			return err
		}
		_, err := r.u32() // type index
		return err
	}
	return fmt.Errorf("plugincompat: unknown import kind 0x%02x", byte(kind))
}
