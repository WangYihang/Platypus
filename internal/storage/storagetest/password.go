package storagetest

import (
	"sync"

	"github.com/WangYihang/Platypus/internal/user"
)

// Password is the one of an account with PasswordHash.
const Password = "of the account"

// PasswordHash is made once, as that is slow on purpose.
var PasswordHash = sync.OnceValue(func() string {
	hash, err := user.HashPassword(Password)
	if err != nil {
		panic(err)
	}
	return hash
})
