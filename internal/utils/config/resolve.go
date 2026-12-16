package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"

	"github.com/WangYihang/Platypus/internal/utils/secretfile"
)

// PostParse resolves derived values and *_FILE secrets, then
// validates the result. Called once after kong has parsed flags, env
// and the config file, so the rest of the program sees a
// fully-resolved, known-good struct.
func (o *Options) PostParse() error {
	if err := o.Resolve(); err != nil {
		return err
	}
	return o.Check()
}

// Resolve fills derived defaults that depend on other fields and
// loads every *_FILE secret. It has no side effects beyond reading
// files and must run exactly once per parse.
func (o *Options) Resolve() error {
	if err := o.resolveListen(); err != nil {
		return err
	}
	if err := o.resolveCAKEK(); err != nil {
		return err
	}
	key, err := secretfile.Resolve("--llm-api-key", o.LLMAPIKey, o.LLMAPIKeyFile)
	if err != nil {
		return err
	}
	o.LLMAPIKey = key
	pw, err := secretfile.Resolve("--pyroscope-password", o.PyroscopePassword, o.PyroscopePasswordFile)
	if err != nil {
		return err
	}
	o.PyroscopePassword = pw
	return nil
}

// resolveListen defaults --listen to 0.0.0.0:<external port>.
// Operators behind a reverse proxy (where external port != bind port)
// set --listen explicitly; everyone else gets the same port on both
// sides.
func (o *Options) resolveListen() error {
	if o.Listen != "" {
		return nil
	}
	_, port, err := net.SplitHostPort(o.ExternalAddr)
	if err != nil {
		return fmt.Errorf("--external-addr must be host:port: %w", err)
	}
	o.Listen = "0.0.0.0:" + port
	return nil
}

// resolveCAKEK loads --ca-kek-file into CAKEK. With --ca-kek-generate
// a missing file is not an error: the server creates it on first
// start (see KEKGeneratePending).
func (o *Options) resolveCAKEK() error {
	if o.KEKGeneratePending() {
		return nil
	}
	kek, err := secretfile.Resolve("--ca-kek", o.CAKEK, o.CAKEKFile)
	if err != nil {
		return err
	}
	o.CAKEK = kek
	return nil
}

// KEKGeneratePending reports whether --ca-kek-generate is set and the
// --ca-kek-file it names does not exist yet, i.e. the server must
// create the key at startup.
func (o *Options) KEKGeneratePending() bool {
	if !o.CAKEKGenerate || o.CAKEKFile == "" || o.CAKEK != "" {
		return false
	}
	_, err := os.Stat(o.CAKEKFile)
	return errors.Is(err, fs.ErrNotExist)
}
