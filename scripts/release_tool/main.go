// release_tool holds the signing steps of the release pipeline
// (docs/releasing.md). Run from the repository root:
//
//	go run ./scripts/release_tool keygen   [-secret PATH] [-pub PATH]
//	go run ./scripts/release_tool check    [-secret PATH] [-pub PATH]
//	go run ./scripts/release_tool sign-release -secret PATH -checksums dist/checksums.txt -version vX.Y.Z
//	go run ./scripts/release_tool sign-manifest -secret PATH -manifest PATH
//	go run ./scripts/release_tool archives -version vX.Y.Z -date RFC3339 -chart CHART.tgz -out DIR
//	go run ./scripts/release_tool packages -checksums dist/checksums.txt -version vX.Y.Z -out DIR
//	go run ./scripts/release_tool describe -secret PATH -version vX.Y.Z -dir dist [-images server=PATH,agent=PATH]
//	go run ./scripts/release_tool latest -version vX.Y.Z < TAGS
//	go run ./scripts/release_tool image-agents -checksums dist/checksums.txt -dir DIR
//	go run ./scripts/release_tool verify   [-pub PATH] -dir dist [-extra internal/ipinfo/data,build/release]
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
// sign-manifest signs an existing manifest (e.g. the server image's
// embedded release manifest) and writes <manifest>.sig. The Dockerfile
// runs it with the release key mounted as a BuildKit secret, so the
// self-contained agent tree in the image is signed by the same key as
// the GitHub Release.
//
// archives writes compose.yaml and platypus-compose.tar.gz, both naming the
// version, and packs the chart again, so that all depend on the commit only.
//
// packages writes the Homebrew formula and the Scoop manifest of platypus-cli.
// describe writes release.json, which a server reads before it upgrades: the
// schema, the oldest secure version (scripts/secure-from) and the digests of the
// images, from the metadata files of buildx.
//
// latest prints whether the version is final and no final one of the tags is
// higher. image-agents checks that the agents in DIR, as the server image has
// them (<os>/<arch>/platypus-agent[.exe]), are those of the release.
//
// verify checks both signatures and that a file with each sha256 listed
// in checksums.txt exists (goreleaser keeps binaries in per-build
// directories and names them only at upload).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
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
		return errors.New("usage: release_tool keygen|check|sign-release|sign-manifest|describe|archives|packages|latest|image-agents|verify [flags]")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	secret := fs.String("secret", defaultSecret, "release signing secret (PKCS#8 PEM)")
	pub := fs.String("pub", defaultPub, "release public key (base64)")
	checksums := fs.String("checksums", "", "goreleaser checksums.txt to sign")
	manifestPath := fs.String("manifest", "", "human-readable server manifest to sign (sign-manifest)")
	version := fs.String("version", "", "release version (vX.Y.Z[-pre])")
	channel := fs.String("channel", "stable", "channel named in the agent manifest")
	dir := fs.String("dir", "dist", "directory holding the release assets")
	extra := fs.String("extra", "internal/ipinfo/data,build/release", "comma-separated directories holding release extra files (verify)")
	out := fs.String("out", "build/release/packages", "where packages and archives write their files")
	date := fs.String("date", "", "time of the files in the archives, RFC 3339 (archives)")
	chart := fs.String("chart", "", "packaged Helm chart to pack again (archives)")
	secureFrom := fs.String("secure-from", "scripts/secure-from", "file with the oldest version without a known security problem (describe)")
	images := fs.String("images", "", "name=metadata file of buildx, comma-separated (describe)")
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
	case "sign-manifest":
		return signManifest(*secret, *manifestPath)
	case "packages":
		return writePackages(*checksums, *version, *out)
	case "archives":
		at, err := time.Parse(time.RFC3339, *date)
		if err != nil {
			return err
		}
		return errors.Join(writeCompose("deploy", *version, *out, at), repack(*chart, at))
	case "describe":
		return describeRelease(*secret, *dir, *version, *secureFrom, *images)
	case "latest":
		tags, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		fmt.Println(isLatest(*version, strings.Fields(string(tags))))
		return nil
	case "image-agents":
		return checkImageAgents(*dir, *checksums, os.Stdout)
	case "verify":
		return verifyRelease(*pub, *dir, os.Stdout, strings.Split(*extra, ",")...)
	}
	return fmt.Errorf("unknown command %q", args[0])
}
