package optoken

import (
	"encoding/hex"
	"time"
)

// OldSecret is the secret that a token had before its current one.
type OldSecret struct {
	// Hash is its Hash without a mark; empty if the token never had another.
	Hash []byte
	// Until is when it stops working.
	Until time.Time
}

func (o OldSecret) works(now time.Time) bool { return len(o.Hash) > 0 && now.Before(o.Until) }

// SecretID tells the secrets of one token apart, for what was opened with one
// of them: the beginning of its Hash.
func SecretID(hash []byte) string { return hex.EncodeToString(hash[:min(8, len(hash))]) }

// Match says which secret of the token was presented: its SecretID, and
// whether it is the old one. ok is false for any other.
func (v *Verified) Match(secret []byte, now time.Time) (id string, old, ok bool) {
	hash := Hash(secret)
	current, before := Matches(secret, v.Hash, v.Mark()), Equal(hash, v.Old.Hash)
	switch {
	case current:
		return SecretID(hash), false, true
	case before && v.Old.works(now):
		return SecretID(hash), true, true
	}
	return "", false, false
}

// SecretWorks says whether what was opened with the secret of this id may go
// on. current is the Hash without a mark. A server that does not know of ids
// notes none: that is good only while the token has had one secret.
func SecretWorks(id string, current []byte, old OldSecret, now time.Time) bool {
	if id == "" {
		return len(old.Hash) == 0
	}
	return id == SecretID(current) || old.works(now) && id == SecretID(old.Hash)
}
