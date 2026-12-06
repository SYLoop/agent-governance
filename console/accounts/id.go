package accounts

import (
	"crypto/rand"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// dummyHash is compared when the email is unknown so the failure takes
// about as long as a wrong password. It is not a credential.
var dummyHash []byte

func init() {
	var err error
	dummyHash, err = bcrypt.GenerateFromPassword([]byte("unknown-account"), bcrypt.MinCost)
	if err != nil {
		panic(err)
	}
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
