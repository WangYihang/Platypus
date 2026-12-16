// release_tool holds the signing steps of the release pipeline
// (docs/releasing.md). Run from the repository root:
//
//	go run ./scripts/release_tool keygen   [-secret PATH] [-pub PATH]
//	go run ./scripts/release_tool check    [-secret PATH] [-pub PATH]
//	go run ./scripts/release_tool sign-release -secret PATH -checksums dist/checksums.txt -version vX.Y.Z
//	go run ./scripts/release_tool verify   [-pub PATH] -dir dist [-extra internal/ipinfo/data]
//
// keygen mints the dedicated Ed25519 release key: the secret (PKCS#8
// PEM, mode 0600, gitignored) and the public key (base64 of the 32 raw
// bytes, committed). It refuses to overwrite either file.
//
// sign-release runs as goreleaser's sign step for checksums.txt. It
// writes checksums.txt.sig, then builds agent-manifest.json (the
// manifest the server's Distributor serves, listing every
// platypus-agent_<os>_<arch> binary in checksums.txt) and signs it as
// agent-manifest.json.sig. Signatures are 64 raw bytes.
//
// verify checks both signatures and that a file with each sha256 listed
// in checksums.txt exists (goreleaser keeps binaries in per-build
// directories and names them only at upload).
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

const (
	defaultSecret = "scripts/.release-signing.secret"
	defaultPub    = "scripts/release-signing.pub"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release_tool:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: release_tool keygen|check|sign-release|verify [flags]")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	secret := fs.String("secret", defaultSecret, "release signing secret (PKCS#8 PEM)")
	pub := fs.String("pub", defaultPub, "release public key (base64)")
	checksums := fs.String("checksums", "", "goreleaser checksums.txt to sign")
	version := fs.String("version", "", "release version (vX.Y.Z[-pre])")
	channel := fs.String("channel", "stable", "channel named in the agent manifest")
	dir := fs.String("dir", "dist", "directory holding the release assets")
	extra := fs.String("extra", "internal/ipinfo/data", "directory holding release extra files (verify)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "keygen":
		return keygen(*secret, *pub, os.Stdout)
	case "check":
		return checkPair(*secret, *pub)
	case "sign-release":
		return signRelease(*secret, *checksums, *version, *channel)
	case "verify":
		return verifyRelease(*pub, *dir, os.Stdout, *extra)
	}
	return fmt.Errorf("unknown command %q", args[0])
}
