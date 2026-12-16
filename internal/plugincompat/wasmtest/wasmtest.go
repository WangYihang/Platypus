// Package wasmtest hand-builds tiny wasm modules for tests: a type
// section plus an import section, nothing else. Such a module is valid
// and loads anywhere its imports resolve.
package wasmtest

// Value types, as encoded in the wasm binary format.
const (
	I32 byte = 0x7f
	I64 byte = 0x7e
)

// FuncImport is one imported function.
type FuncImport struct {
	Module, Name    string
	Params, Results []byte
}

// Module returns a wasm binary that imports the given functions.
func Module(imports ...FuncImport) []byte {
	var types, imps []byte
	types = appendU32(types, uint32(len(imports)))
	imps = appendU32(imps, uint32(len(imports)))
	for i, im := range imports {
		types = append(types, 0x60)
		types = appendU32(types, uint32(len(im.Params)))
		types = append(types, im.Params...)
		types = appendU32(types, uint32(len(im.Results)))
		types = append(types, im.Results...)

		imps = appendName(imps, im.Module)
		imps = appendName(imps, im.Name)
		imps = append(imps, 0x00) // func
		imps = appendU32(imps, uint32(i))
	}
	out := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	if len(imports) == 0 {
		return out
	}
	out = appendSection(out, 1, types)
	out = appendSection(out, 2, imps)
	return out
}

// Funcs is shorthand for imports of `() -> ()` functions from one
// module, enough for anything that only reads the import section.
func Funcs(module string, names ...string) []FuncImport {
	out := make([]FuncImport, 0, len(names))
	for _, n := range names {
		out = append(out, FuncImport{Module: module, Name: n})
	}
	return out
}

func appendSection(b []byte, id byte, body []byte) []byte {
	b = append(b, id)
	b = appendU32(b, uint32(len(body)))
	return append(b, body...)
}

func appendName(b []byte, s string) []byte {
	b = appendU32(b, uint32(len(s)))
	return append(b, s...)
}

func appendU32(b []byte, v uint32) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b = append(b, c|0x80)
			continue
		}
		return append(b, c)
	}
}
