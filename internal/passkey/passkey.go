// Package passkey signs people in with a passkey (WebAuthn). It makes and
// checks challenges, says which addresses may use one, and leaves the
// cryptography to go-webauthn. See docs/design/passkeys.md.
package passkey

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

// MaxPerUser is how many passkeys one user may have.
const MaxPerUser = 20

// challengeFor is how long the browser has for its answer.
const challengeFor = 5 * time.Minute

// Purpose is what a challenge is for.
type Purpose string

// The purposes.
const (
	SignIn  Purpose = "sign-in"
	Add     Purpose = "add"
	Confirm Purpose = "confirm"
)

// Binding is what a challenge belongs to: the answer counts for nothing else.
type Binding struct {
	Purpose Purpose
	// Session is the one that asked, "" at sign-in.
	Session string
}

// Used is a challenge that was answered. It has to be stored, so that it works
// once.
type Used struct {
	Hash string
	Ends time.Time
}

const (
	nonceBytes     = 16
	challengeBytes = nonceBytes + 8 + sha256.Size
)

// newChallenge needs no store: any replica can check it.
func newChallenge(b Binding, name string, now time.Time) ([]byte, error) {
	out := make([]byte, nonceBytes, challengeBytes)
	_, _ = rand.Read(out)
	out = binary.BigEndian.AppendUint64(out, uint64(now.Add(challengeFor).UnixMilli())) //nolint:gosec // G115: a date of ours
	mac, err := seal(out, b, name)
	return append(out, mac...), err
}

func seal(head []byte, b Binding, name string) ([]byte, error) {
	key, err := cryptobox.Derive("platypus-passkey-challenge/v1")
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(head)
	for _, part := range []string{string(b.Purpose), name, b.Session} {
		mac.Write(binary.BigEndian.AppendUint32(nil, uint32(len(part)))) //nolint:gosec // G115: short texts
		mac.Write([]byte(part))
	}
	return mac.Sum(nil), nil
}

// checkChallenge refuses one that this server did not make for b and name, or
// that is too old.
func checkChallenge(text string, b Binding, name string, now time.Time) (Used, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(raw) != challengeBytes {
		return Used{}, errors.New("passkey: not a challenge of this server")
	}
	head, got := raw[:nonceBytes+8], raw[nonceBytes+8:]
	want, err := seal(head, b, name)
	if err != nil {
		return Used{}, err
	}
	if !hmac.Equal(got, want) {
		return Used{}, errors.New("passkey: not a challenge of this server for this")
	}
	ends := time.UnixMilli(int64(binary.BigEndian.Uint64(head[nonceBytes:]))) //nolint:gosec // G115: sealed by us
	if !now.Before(ends) {
		return Used{}, errors.New("passkey: the challenge is too old")
	}
	sum := sha256.Sum256(raw)
	return Used{Hash: base64.RawURLEncoding.EncodeToString(sum[:]), Ends: ends}, nil
}

// Person is a user to WebAuthn.
type Person struct {
	ID, Name string
	// Credentials are their passkeys for one name.
	Credentials []Credential
}

// Credential is the public part of a passkey, as Marshal writes it.
type Credential = webauthn.Credential

// WebAuthnID implements webauthn.User.
func (p *Person) WebAuthnID() []byte { return []byte(p.ID) }

// WebAuthnName implements webauthn.User.
func (p *Person) WebAuthnName() string { return p.Name }

// WebAuthnDisplayName implements webauthn.User.
func (p *Person) WebAuthnDisplayName() string { return p.Name }

// WebAuthnCredentials implements webauthn.User.
func (p *Person) WebAuthnCredentials() []webauthn.Credential { return p.Credentials }

// ID names a passkey in the database and in addresses of the API.
func ID(credentialID []byte) string {
	sum := sha256.Sum256(credentialID)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Marshal is what the database keeps. It has no secret.
func Marshal(c *Credential) (string, error) {
	kept := *c
	kept.Attestation = webauthn.CredentialAttestation{}
	raw, err := json.Marshal(&kept)
	return string(raw), err
}

// Unmarshal reads what Marshal wrote.
func Unmarshal(text string) (c Credential, err error) {
	if err = json.Unmarshal([]byte(text), &c); err != nil {
		err = fmt.Errorf("passkey: read a stored passkey: %w", err)
	}
	return c, err
}

func party(at Place) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPID: at.Name, RPDisplayName: "Platypus", RPOrigins: []string{at.Origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification: protocol.VerificationRequired,
		},
	})
}

// CreationOptions are what the browser needs to make a passkey for who.
func CreationOptions(at Place, who *Person, session string, now time.Time) (*protocol.PublicKeyCredentialCreationOptions, error) {
	rp, err := party(at)
	if err != nil {
		return nil, err
	}
	challenge, err := newChallenge(Binding{Purpose: Add, Session: session}, at.Name, now)
	if err != nil {
		return nil, err
	}
	known := make([]protocol.CredentialDescriptor, 0, len(who.Credentials))
	for _, c := range who.Credentials {
		known = append(known, c.Descriptor())
	}
	made, _, err := rp.BeginRegistration(who, webauthn.WithExclusions(known), func(o *protocol.PublicKeyCredentialCreationOptions) error {
		o.Challenge, o.Timeout = challenge, int(challengeFor.Milliseconds())
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &made.Response, nil
}

// RequestOptions are what the browser needs to use a passkey: any for the name
// at sign-in, else one of who.
func RequestOptions(at Place, who *Person, b Binding, now time.Time) (*protocol.PublicKeyCredentialRequestOptions, error) {
	rp, err := party(at)
	if err != nil {
		return nil, err
	}
	challenge, err := newChallenge(b, at.Name, now)
	if err != nil {
		return nil, err
	}
	options := []webauthn.LoginOption{webauthn.WithChallenge(challenge), func(o *protocol.PublicKeyCredentialRequestOptions) error {
		o.Timeout = int(challengeFor.Milliseconds())
		return nil
	}}
	var made *protocol.CredentialAssertion
	if who == nil {
		made, _, err = rp.BeginDiscoverableLogin(options...)
	} else {
		made, _, err = rp.BeginLogin(who, options...)
	}
	if err != nil {
		return nil, err
	}
	return &made.Response, nil
}

// Refused is an answer of a browser that does not count.
type Refused struct{ Err error }

func (e *Refused) Error() string { return "passkey: " + cause(e.Err) }

func (e *Refused) Unwrap() error { return e.Err }

// cause has the detail that go-webauthn keeps apart.
func cause(err error) string {
	if p, ok := errors.AsType[*protocol.Error](err); ok && p.Details != "" {
		return p.Details
	}
	return err.Error()
}

func refuse(err error) error { return &Refused{Err: err} }

// Made is a new passkey.
type Made struct {
	Place      Place
	Credential *Credential
	Used       Used
}

// Create checks the answer to CreationOptions.
func (a Addresses) Create(known []string, who *Person, session string, answer []byte, now time.Time) (*Made, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return nil, refuse(err)
	}
	client := parsed.Response.CollectedClientData
	at, used, err := a.check(known, client, Binding{Purpose: Add, Session: session}, now)
	if err != nil {
		return nil, err
	}
	rp, err := party(at)
	if err != nil {
		return nil, err
	}
	c, err := rp.CreateCredential(who, webauthn.SessionData{
		Challenge: client.Challenge, RelyingPartyID: at.Name, UserID: who.WebAuthnID(),
		UserVerification: protocol.VerificationRequired, CredParams: webauthn.CredentialParametersDefault(),
	}, parsed)
	if err != nil {
		return nil, refuse(err)
	}
	return &Made{Place: at, Credential: c, Used: used}, nil
}

// Assertion is a well-formed answer to RequestOptions, for a challenge of this
// server. The signature is not checked yet: Verify does that.
type Assertion struct {
	// ID is that of the passkey (ID), and UserID what it says about its user.
	ID, UserID string
	Place      Place
	Used       Used
	parsed     *protocol.ParsedCredentialAssertionData
}

// Read checks all of an answer to RequestOptions that needs no passkey.
func (a Addresses) Read(known []string, b Binding, answer []byte, now time.Time) (*Assertion, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return nil, refuse(err)
	}
	at, used, err := a.check(known, parsed.Response.CollectedClientData, b, now)
	if err != nil {
		return nil, err
	}
	return &Assertion{
		ID: ID(parsed.RawID), UserID: string(parsed.Response.UserHandle), Place: at, Used: used, parsed: parsed,
	}, nil
}

// Verify checks the answer with the passkey of who, their only one here, and
// returns it with its new counter.
func (s *Assertion) Verify(who *Person) (*Credential, error) {
	rp, err := party(s.Place)
	if err != nil {
		return nil, err
	}
	session := webauthn.SessionData{
		Challenge: s.parsed.Response.CollectedClientData.Challenge, RelyingPartyID: s.Place.Name,
		UserID: who.WebAuthnID(), UserVerification: protocol.VerificationRequired,
	}
	c, err := rp.ValidateLogin(who, session, s.parsed)
	if err != nil {
		return nil, refuse(err)
	}
	if c.Authenticator.CloneWarning {
		return nil, refuse(errors.New("the counter did not grow: there may be a copy of the passkey"))
	}
	return c, nil
}

// check finds the place that the browser signed, and refuses any but one that
// this server knows, and a challenge that is not for it.
func (a Addresses) check(known []string, client protocol.CollectedClientData, b Binding, now time.Time) (Place, Used, error) {
	at, why := a.fromOrigin(known, client.Origin)
	if why != "" {
		return Place{}, Used{}, refuse(fmt.Errorf("the address %.200q cannot be used: %s", client.Origin, why))
	}
	used, err := checkChallenge(client.Challenge, b, at.Name, now)
	if err != nil {
		return Place{}, Used{}, refuse(err)
	}
	return at, used, nil
}
