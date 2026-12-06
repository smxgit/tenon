package argon2_test

import (
	"fmt"

	"github.com/smxgit/tenon/starters/argon2"
)

// Pass it to the login as the hasher, keeping PBKDF2 for older accounts:
// security.Hashers(argon2.New(), security.PBKDF2{}).
func ExampleNew() {
	h := argon2.New()
	phc, _ := h.Hash("correct horse")
	ok, _, _ := h.Verify("correct horse", phc)
	fmt.Println(phc[:10], ok)
	// Output: $argon2id$ true
}
