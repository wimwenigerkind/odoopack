package installer

import (
	"os"
	"testing"

	"github.com/zalando/go-keyring"
)

// Token lookups must not reach the keychain of the machine running the tests.
func TestMain(m *testing.M) {
	keyring.MockInit()
	os.Exit(m.Run())
}
