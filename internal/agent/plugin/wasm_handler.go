package plugin

import "strings"

// wasmHandlerPrefix is the manifest marker that flips a streams[]
// entry from "claim-only host provider dispatch" (host_handler =
// "agent.X") to "wasm-mediated dispatch through this plugin's wasm"
// (host_handler = "wasm:<method_name>"). Centralised so the
// dispatcher + the manifest validator stay in sync.
const wasmHandlerPrefix = "wasm:"

// parseWasmHandler returns the method of a "wasm:<method>" handler. Anything
// else, also "wasm:" without a method, is false, and the stream is
// unsupported.
func parseWasmHandler(handler string) (method string, isWasm bool) {
	if !strings.HasPrefix(handler, wasmHandlerPrefix) {
		return "", false
	}
	method = handler[len(wasmHandlerPrefix):]
	if method == "" {
		return "", false
	}
	return method, true
}
