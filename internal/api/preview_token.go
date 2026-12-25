package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"
)

// PreviewSigner signs URLs for <video> and <audio>, which cannot send an
// Authorization header. The key is made at the start and only in memory, so a
// URL does not outlive the server, and the database cannot help to forge one.
//
//	GET /api/v1/projects/<pid>/agents/<aid>/fs/read
//	    ?path=<urlencoded path>
//	    &user=<id of the user who made it>
//	    &as=<user of the host who reads the file; only if the role names one>
//	    &exp=<unix-seconds>
//	    &preview_token=<base64url HMAC-SHA256>
//
// It signs all of them, so a token for one file cannot read another. The user is
// there for the activity log and gives no access.
type PreviewSigner struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// DefaultPreviewTTL is how long a freshly-minted preview URL stays
// valid. Long enough to survive a slow seek to the end of a video;
// short enough that an accidentally-leaked URL can't be replayed for
// hours. 5 minutes is the same horizon S3 / Cloud Storage default to
// for one-shot presigned URLs.
const DefaultPreviewTTL = 5 * time.Minute

// NewPreviewSigner reads 32 bytes of OS entropy as the HMAC secret.
// Process-local; persistence is intentionally not offered.
func NewPreviewSigner() (*PreviewSigner, error) {
	s := make([]byte, 32)
	if _, err := rand.Read(s); err != nil {
		return nil, fmt.Errorf("preview signer: read entropy: %w", err)
	}
	return &PreviewSigner{secret: s, ttl: DefaultPreviewTTL, now: time.Now}, nil
}

// NewSharedPreviewSigner derives the HMAC secret from a secret every
// replica holds (the replica secret, #425), so a preview URL minted by
// one replica verifies on another. The derived key is used for nothing
// else. The version changes with
// what is signed: a URL of the other form is then a wrong one (401).
// PreviewFile.As is signed only if there is one, so that during an update an
// older replica takes a URL without it, and refuses one with it.
func NewSharedPreviewSigner(clusterSecret []byte) *PreviewSigner {
	m := hmac.New(sha256.New, clusterSecret)
	m.Write([]byte("platypus-preview-token/v2"))
	return &PreviewSigner{secret: m.Sum(nil), ttl: DefaultPreviewTTL, now: time.Now}
}

// PreviewFile is what a URL is for.
type PreviewFile struct {
	ProjectID, AgentID string
	UserID             string // who made it
	Path               string
	As                 string // the user of the host who reads it, "" for the agent
}

// Sign returns (token, exp). exp is the unix-seconds wall-clock the
// caller embeds into the URL; both fields ride next to each other so
// the verifier can distinguish a token tampered to extend its TTL
// (signature mismatch) from a legitimately-expired one (signature ok,
// now > exp).
func (s *PreviewSigner) Sign(f PreviewFile) (string, int64) {
	exp := s.now().Add(s.ttl).Unix()
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(canonicalPreviewString(f, exp)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), exp
}

// Verify rebuilds the canonical string from the URL's view of the
// world and checks the supplied token matches. Returns false on any
// of: malformed token, signature mismatch, or expired exp.
func (s *PreviewSigner) Verify(f PreviewFile, exp int64, token string) bool {
	if token == "" {
		return false
	}
	given, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(canonicalPreviewString(f, exp)))
	if !hmac.Equal(given, mac.Sum(nil)) {
		return false
	}
	if s.now().Unix() > exp {
		return false
	}
	return true
}

// canonicalPreviewString is what Sign and Verify hash. The parts are quoted, so
// that no two inputs give the same string.
func canonicalPreviewString(f PreviewFile, exp int64) string {
	parts := []string{f.ProjectID, f.AgentID, f.UserID, f.Path}
	if f.As != "" {
		parts = append(parts, f.As)
	}
	return fmt.Sprintf("%q %d", parts, exp)
}
