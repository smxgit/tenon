package security_test

import (
	"fmt"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/security"
)

// Sessions kept in the database are seen by every instance.
func ExampleNewSQLStore() {
	tenon.Run(func(a *tenon.App) error {
		db := a.Database()
		a.SessionStore(security.NewSQLStore(db))
		return nil
	})
}

// A second factor with an authenticator app: store the secret with the
// account, show URI as a QR code, then check the codes the user types.
func ExampleTOTP() {
	totp := security.TOTP{Secret: security.NewTOTPSecret()}
	uri := totp.URI("Shop", "ana@example.com")
	now := time.Now()
	_, ok := totp.Verify(totp.Code(now), now, 0)
	fmt.Println(uri[:15], ok)
	// Output: otpauth://totp/ true
}

// Passkeys are bound to the site's domain; the handlers call
// BeginRegistration and FinishRegistration, then BeginLogin and FinishLogin.
func ExampleNewPasskeys() {
	passkeys, err := security.NewPasskeys(security.PasskeyOptions{
		RPID:    "shop.example",
		RPName:  "Shop",
		Origins: []string{"https://shop.example"},
	})
	fmt.Println(passkeys != nil, err)
	// Output: true <nil>
}
