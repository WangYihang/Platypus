package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/releases"
)

const agentPrefix = "platypus-agent_"

type manifestArtifact struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Key    string `json:"key"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// manifest mirrors core.Manifest, which the server serves and agents
// verify; Key is the release asset name.
type manifest struct {
	Version    string             `json:"version"`
	Channel    string             `json:"channel"`
	ReleasedAt time.Time          `json:"released_at"`
	Artifacts  []manifestArtifact `json:"artifacts"`
}

func signRelease(secretPath, checksumsPath, version, channel string) error {
	if checksumsPath == "" || version == "" {
		return errors.New("sign-release needs -checksums and -version")
	}
	priv, err := loadSecret(secretPath)
	if err != nil {
		return err
	}
	sums, err := os.ReadFile(checksumsPath) //nolint:gosec // G304: goreleaser-given path
	if err != nil {
		return err
	}
	if err := writeSig(priv, checksumsPath, sums); err != nil {
		return err
	}
	dir := filepath.Dir(checksumsPath)
	m, err := agentManifest(dir, releases.ParseChecksums(sums), version, channel)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, releases.AgentManifestAsset)
	if err := os.WriteFile(path, raw, 0o644); err != nil { //nolint:gosec // G306: a release asset
		return err
	}
	return writeSig(priv, path, raw)
}

func writeSig(priv ed25519.PrivateKey, path string, data []byte) error {
	return os.WriteFile(path+releases.SignatureSuffix, ed25519.Sign(priv, data), 0o644) //nolint:gosec // G306: a release asset
}

// signManifest signs an already-written manifest in place, producing
// <manifest>.sig. Used by the server image build for its embedded
// release tree; the secret arrives as a BuildKit mount and never lands
// in a layer.
func signManifest(secretPath, manifestPath string) error {
	if manifestPath == "" {
		return errors.New("sign-manifest needs -manifest")
	}
	priv, err := loadSecret(secretPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(manifestPath) //nolint:gosec // G304: build-time manifest path
	if err != nil {
		return err
	}
	return writeSig(priv, manifestPath, data)
}

// agentManifest lists the platypus-agent_<os>_<arch>[.exe] binaries of
// sums. goreleaser keeps each binary in its build directory under dir
// and only names it at upload, so files are found by content.
func agentManifest(dir string, sums map[string]string, version, channel string) (*manifest, error) {
	m := &manifest{Version: version, Channel: channel, ReleasedAt: time.Now().UTC().Truncate(time.Second)}
	files, err := indexBySHA(dir)
	if err != nil {
		return nil, err
	}
	for name, sum := range sums {
		goos, arch, ok := parseAgentAsset(name)
		if !ok {
			continue
		}
		f, ok := files[sum]
		if !ok {
			return nil, fmt.Errorf("%s: no file under %s has sha256 %s", name, dir, sum)
		}
		m.Artifacts = append(m.Artifacts, manifestArtifact{OS: goos, Arch: arch, Key: name, Size: f.size, SHA256: sum})
	}
	if len(m.Artifacts) == 0 {
		return nil, fmt.Errorf("no %s<os>_<arch> binaries listed in checksums", agentPrefix)
	}
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Key < m.Artifacts[j].Key })
	return m, nil
}

// parseAgentAsset splits platypus-agent_<os>_<arch>[.exe].
func parseAgentAsset(name string) (goos, arch string, ok bool) {
	rest, found := strings.CutPrefix(name, agentPrefix)
	if !found {
		return "", "", false
	}
	rest = strings.TrimSuffix(rest, ".exe")
	goos, arch, found = strings.Cut(rest, "_")
	if !found || goos == "" || arch == "" || strings.ContainsAny(arch, "_.") {
		return "", "", false
	}
	return goos, arch, true
}

// verifyRelease re-checks what sign-release produced, as a final gate
// before publishing: both signatures, and a file with the listed sha256
// for every entry (under dir, or extraDirs for goreleaser extra files).
func verifyRelease(pubPath, dir string, out io.Writer, extraDirs ...string) error {
	pub, err := loadPub(pubPath)
	if err != nil {
		return err
	}
	sums, err := verifiedFile(pub, filepath.Join(dir, releases.ChecksumsAsset))
	if err != nil {
		return err
	}
	listed := releases.ParseChecksums(sums)
	files, err := indexBySHA(append([]string{dir}, extraDirs...)...)
	if err != nil {
		return err
	}
	for name, sum := range listed {
		if _, ok := files[sum]; !ok {
			return fmt.Errorf("%s: no file has the sha256 checksums.txt lists (%s)", name, sum)
		}
	}
	raw, err := verifiedFile(pub, filepath.Join(dir, releases.AgentManifestAsset))
	if err != nil {
		return err
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	for _, a := range m.Artifacts {
		if listed[a.Key] != a.SHA256 {
			return fmt.Errorf("manifest entry %s does not match checksums.txt", a.Key)
		}
	}
	_, _ = fmt.Fprintf(out, "verified %d assets and %d agent binaries (%s)\n", len(listed), len(m.Artifacts), m.Version)
	return nil
}

// checkImageAgents compares the agents of a server image, in dir as
// <os>/<arch>/platypus-agent[.exe], with checksums.txt of the release.
func checkImageAgents(dir, checksumsPath string, out io.Writer) error {
	sums, err := os.ReadFile(checksumsPath) //nolint:gosec // G304: release dir
	if err != nil {
		return err
	}
	listed := releases.ParseChecksums(sums)
	files, err := filepath.Glob(filepath.Join(dir, "*", "*", "platypus-agent*"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no agents in %s", dir)
	}
	for _, file := range files {
		arch := filepath.Dir(file)
		name := agentPrefix + filepath.Base(filepath.Dir(arch)) + "_" + filepath.Base(arch) + filepath.Ext(file)
		sum, err := fileSHA256(file)
		if err != nil {
			return err
		}
		if listed[name] != sum {
			return fmt.Errorf("%s in the image is not the one of the release: compare both with go version -m", name)
		}
	}
	_, _ = fmt.Fprintf(out, "%d agents in the server image are those of the release\n", len(files))
	return nil
}

func verifiedFile(pub ed25519.PublicKey, path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: release dir
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(path + releases.SignatureSuffix) //nolint:gosec // G304: release dir
	if err != nil {
		return nil, err
	}
	if err := releases.Verify(pub, data, sig); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

type indexed struct {
	path string
	size int64
}

// indexBySHA hashes every regular file under dirs.
func indexBySHA(dirs ...string) (map[string]indexed, error) {
	idx := map[string]indexed{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			sum, err := fileSHA256(path)
			if err != nil {
				return err
			}
			idx[sum] = indexed{path: path, size: info.Size()}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return idx, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: release dir
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
