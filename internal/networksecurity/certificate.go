package networksecurity

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// maxNames of a certificate are kept, NamesTotal counts all.
const maxNames = 100

// Certificate is what the first certificate of a file says. The certificate
// itself is not kept.
type Certificate struct {
	Path string `json:"path"`
	// Error says why it could not be read; then nothing else is set.
	Error         string   `json:"error,omitempty"`
	Subject       string   `json:"subject,omitempty"`
	Issuer        string   `json:"issuer,omitempty"`
	Names         []string `json:"names" jsonschema:"DNS names and IP addresses it is for, the first 100."`
	NamesTotal    int      `json:"names_total"`
	NotBeforeUnix int64    `json:"not_before_unix,omitempty"`
	NotAfterUnix  int64    `json:"not_after_unix,omitempty" jsonschema:"When it expires."`
	Key           string   `json:"key,omitempty" jsonschema:"Type and size of its key, e.g. RSA 2048."`
	Signature     string   `json:"signature,omitempty"`
	SelfSigned    bool     `json:"self_signed"`
	CA            bool     `json:"ca" jsonschema:"It may issue others."`
	// More certificates are after it in the file.
	More int `json:"more" jsonschema:"Certificates after it in the file."`

	weak string
}

// readCertificate never fails on what is in the file, only on an item that is
// none.
func readCertificate(raw json.RawMessage) (*Certificate, error) {
	var in struct {
		Path string `json:"path"`
		DER  []byte `json:"der"`
		More int    `json:"more"`
	}
	c := &Certificate{Names: []string{}}
	err := json.Unmarshal(raw, &in)
	c.Path, c.More = in.Path, in.More
	var corrupt base64.CorruptInputError
	if errors.As(err, &corrupt) {
		c.Error, err = "not base64", nil
		return c, err
	}
	if err != nil {
		return c, err
	}
	cert, err := x509.ParseCertificate(in.DER)
	if err != nil {
		c.Error = err.Error()
		return c, nil
	}
	c.fill(cert)
	return c, nil
}

func (c *Certificate) fill(cert *x509.Certificate) {
	c.Subject, c.Issuer = cert.Subject.String(), cert.Issuer.String()
	names := append([]string{}, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		names = append(names, ip.String())
	}
	c.NamesTotal = len(names)
	c.Names = names[:min(len(names), maxNames)]
	c.NotBeforeUnix, c.NotAfterUnix = cert.NotBefore.Unix(), cert.NotAfter.Unix()
	c.Signature, c.CA = cert.SignatureAlgorithm.String(), cert.IsCA
	c.SelfSigned = string(cert.RawSubject) == string(cert.RawIssuer)
	c.Key = cert.PublicKeyAlgorithm.String()
	switch key := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		c.Key = fmt.Sprintf("RSA %d", key.N.BitLen())
		if key.N.BitLen() < minRSABits {
			c.weak = c.Key
		}
	case *ecdsa.PublicKey:
		c.Key = "ECDSA " + key.Curve.Params().Name
	case ed25519.PublicKey:
		c.Key = "Ed25519"
	}
	switch cert.SignatureAlgorithm {
	case x509.MD2WithRSA, x509.MD5WithRSA, x509.SHA1WithRSA, x509.DSAWithSHA1, x509.ECDSAWithSHA1:
		// Nobody checks the signature of a self-signed one.
		if !c.SelfSigned {
			c.weak = c.Signature
		}
	}
}

const (
	minRSABits = 2048
	day        = 24 * time.Hour
	expiresLow = 30 * day
	expiresMed = 14 * day
)

// expiry is the flag of a certificate that is about to end, with its
// severity. One that is renewed in time never gets there, however short it
// lives: the last quarter of its life counts at most.
func (c *Certificate) expiry(now time.Time) (flag, severity string) {
	left := time.Unix(c.NotAfterUnix, 0).Sub(now)
	life := time.Duration(c.NotAfterUnix-c.NotBeforeUnix) * time.Second
	switch {
	case c.Error != "":
		return "", ""
	case left <= 0:
		return certificateExpired, medium
	case left > min(expiresLow, life/4):
		return "", ""
	case left <= expiresMed:
		return certificateExpiresSoon, medium
	}
	return certificateExpiresSoon, low
}
