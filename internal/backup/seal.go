package backup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
)

// ErrPassword means that the password does not open the backup.
var ErrPassword = errors.New("wrong password")

// ErrIncomplete means that the end of the backup is missing.
var ErrIncomplete = errors.New("the backup is not complete: its end is missing, or it was damaged")

const ageMagic = "age-encryption.org/v1\n"

// WorkFactor makes each try of a password take about half a second. Only tests
// change it.
var WorkFactor = 18

// seal encrypts what is written to the result. Its Close writes the end,
// without which open fails.
func seal(w io.Writer, password string) (io.WriteCloser, error) {
	r, err := age.NewScryptRecipient(password)
	if err != nil {
		return nil, err
	}
	r.SetWorkFactor(WorkFactor)
	return age.Encrypt(w, r)
}

// open returns the tar.gz in r. password is asked only for an encrypted
// backup.
func open(r io.Reader, password func() (string, error)) (io.Reader, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	start, err := br.Peek(len(ageMagic))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	switch {
	case bytes.Equal(start, []byte(ageMagic)):
	case bytes.HasPrefix(start, []byte{0x1f, 0x8b}):
		return br, nil
	default:
		return nil, errors.New("this is not a backup of platypus-server")
	}
	pw, err := password()
	if err != nil {
		return nil, err
	}
	id, err := age.NewScryptIdentity(pw)
	if err != nil {
		return nil, err
	}
	plain, err := age.Decrypt(br, id)
	if _, ok := errors.AsType[*age.NoIdentityMatchError](err); ok {
		return nil, ErrPassword
	}
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrIncomplete, err)
	}
	return plain, nil
}
