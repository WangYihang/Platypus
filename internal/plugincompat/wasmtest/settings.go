package wasmtest

import "encoding/base64"

// SettingsReader returns a plugin that reads its settings (platypus_config):
// "show" returns them, "leak" writes them to its log and fails with them. For
// tests of what the settings do and of where a secret must not show.
//
//	(module
//	  (import "extism:host/env" "alloc" (func $alloc (param i64) (result i64)))
//	  (import "extism:host/env" "store_u8" (func $store (param i64 i32)))
//	  (import "extism:host/env" "length" (func $length (param i64) (result i64)))
//	  (import "extism:host/env" "config_get" (func $config (param i64) (result i64)))
//	  (import "extism:host/env" "output_set" (func $output (param i64 i64)))
//	  (import "extism:host/env" "error_set" (func $error (param i64)))
//	  (import "platypus" "host_log" (func $log (param i32 i64) (result i32)))
//	  (memory 1)
//	  (data (i32.const 0) "platypus_config")
//	  (func $settings (result i64) (local $key i64) (local $i i32)
//	    (local.set $key (call $alloc (i64.const 15)))
//	    (loop $next
//	      (call $store (i64.add (local.get $key) (i64.extend_i32_u (local.get $i))) (i32.load8_u (local.get $i)))
//	      (local.set $i (i32.add (local.get $i) (i32.const 1)))
//	      (br_if $next (i32.lt_u (local.get $i) (i32.const 15))))
//	    (call $config (local.get $key)))
//	  (func (export "show") (result i32) (local $s i64)
//	    (local.set $s (call $settings))
//	    (call $output (local.get $s) (call $length (local.get $s)))
//	    (i32.const 0))
//	  (func (export "leak") (result i32) (local $s i64)
//	    (local.set $s (call $settings))
//	    (drop (call $log (i32.const 1) (local.get $s)))
//	    (call $error (local.get $s))
//	    (i32.const 1)))
func SettingsReader() []byte {
	module, err := base64.StdEncoding.DecodeString(settingsReader)
	if err != nil {
		panic(err)
	}
	return module
}

const settingsReader = "" +
	"AGFzbQEAAAABIgdgAX4BfmACfn8AYAJ+fgBgAX4AYAJ/fgF/YAABfmAAAX8CtwEHD2V4dGlzbTpob3N0L2VudgVhbGxvYwAAD2V4" +
	"dGlzbTpob3N0L2VudghzdG9yZV91OAABD2V4dGlzbTpob3N0L2VudgZsZW5ndGgAAA9leHRpc206aG9zdC9lbnYKY29uZmlnX2dl" +
	"dAAAD2V4dGlzbTpob3N0L2VudgpvdXRwdXRfc2V0AAIPZXh0aXNtOmhvc3QvZW52CWVycm9yX3NldAADCHBsYXR5cHVzCGhvc3Rf" +
	"bG9nAAQDBAMFBgYFAwEAAQcPAgRzaG93AAgEbGVhawAJClkDLgIBfgF/Qg8QACEAA0AgACABrXwgAS0AABABIAFBAWohASABQQ9J" +
	"DQALIAAQAwsSAQF+EAchACAAIAAQAhAEQQALFQEBfhAHIQBBASAAEAYaIAAQBUEBCwsVAQBBAAsPcGxhdHlwdXNfY29uZmlnAGYE" +
	"bmFtZQE9CAAFYWxsb2MBBXN0b3JlAgZsZW5ndGgDBmNvbmZpZwQGb3V0cHV0BQVlcnJvcgYDbG9nBwhzZXR0aW5ncwIVAwcCAANr" +
	"ZXkBAWkIAQABcwkBAAFzAwkBBwEABG5leHQ="
