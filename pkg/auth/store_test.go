package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestMain(m *testing.M) {
	// No test may reach the keychain of the machine it runs on.
	keyring.MockInit()
	os.Exit(m.Run())
}

// isolate gives the test an empty keychain and its own config directory and
// returns the path of the auth file.
func isolate(t *testing.T) string {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	dir := t.TempDir()
	configDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { configDir = os.UserConfigDir })
	return filepath.Join(dir, "odoopack", "auth.json")
}

func noKeychain(t *testing.T) {
	t.Helper()
	keyring.MockInitWithError(errors.New("no keychain"))
}

func TestSaveTokenUsesKeychain(t *testing.T) {
	file := isolate(t)

	fallback, err := SaveToken("registry.example.com", "odp_pat_secret")
	if err != nil || fallback != nil {
		t.Fatalf("got %+v, %v", fallback, err)
	}
	if got, err := keyring.Get(keyringService, "registry.example.com"); err != nil || got != "odp_pat_secret" {
		t.Fatalf("keychain holds %q, %v", got, err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("auth file written: %v", err)
	}
	if got, err := TokenForURL("https://registry.example.com/registry/v1/addons/acme/health-check"); err != nil || got != "odp_pat_secret" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestSaveTokenFallsBackToFile(t *testing.T) {
	file := isolate(t)
	noKeychain(t)

	fallback, err := SaveToken("registry.example.com:8443", "odp_pat_secret")
	if err != nil {
		t.Fatal(err)
	}
	if fallback == nil || fallback.File != file || fallback.Cause == nil {
		t.Fatalf("got fallback %+v, want one naming %s", fallback, file)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"bearer"`) || !strings.Contains(string(raw), `"registry.example.com:8443": "odp_pat_secret"`) {
		t.Fatalf("auth file holds %s", raw)
	}
	if got, err := TokenForURL("https://registry.example.com:8443/"); err != nil || got != "odp_pat_secret" {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, _ := TokenForURL("https://registry.example.com/"); got != "" {
		t.Fatalf("another port got %q", got)
	}
}

func TestAuthFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix file modes")
	}
	file := isolate(t)
	noKeychain(t)

	if _, err := SaveToken("registry.example.com", "odp_pat_secret"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("auth file has mode %o, want 600", mode)
	}
	dir, err := os.Stat(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}
	if mode := dir.Mode().Perm(); mode != 0o700 {
		t.Fatalf("auth directory has mode %o, want 700", mode)
	}
}

func TestTokenForURLLookupOrder(t *testing.T) {
	isolate(t)
	const rawURL = "https://registry.example.com/"

	noKeychain(t)
	if _, err := SaveToken("registry.example.com", "from-file"); err != nil {
		t.Fatal(err)
	}
	keyring.MockInit()
	if got, _ := TokenForURL(rawURL); got != "from-file" {
		t.Fatalf("got %q, want the file token", got)
	}

	if err := keyring.Set(keyringService, "registry.example.com", "from-keychain"); err != nil {
		t.Fatal(err)
	}
	if got, _ := TokenForURL(rawURL); got != "from-keychain" {
		t.Fatalf("got %q, want the keychain token before the file", got)
	}

	setAuth(t, `{"bearer":{"registry.example.com":"from-env"}}`)
	if got, _ := TokenForURL(rawURL); got != "from-env" {
		t.Fatalf("got %q, want ODOOPACK_AUTH first", got)
	}

	setAuth(t, `{"bearer":{"other.example.com":"from-env"}}`)
	if got, _ := TokenForURL(rawURL); got != "from-keychain" {
		t.Fatalf("got %q, want the keychain for a host ODOOPACK_AUTH does not hold", got)
	}
}

func TestTokenForURLRejectsMalformedFile(t *testing.T) {
	file := isolate(t)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"baerer":{"registry.example.com":"secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := TokenForURL("https://registry.example.com/")
	if err == nil || !strings.Contains(err.Error(), file) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("got error %v, want one naming the file without the token", err)
	}
}

func TestDeleteTokenRemovesKeychainAndFile(t *testing.T) {
	file := isolate(t)
	noKeychain(t)
	if _, err := SaveToken("registry.example.com", "from-file"); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveToken("other.example.com", "other"); err != nil {
		t.Fatal(err)
	}
	keyring.MockInit()
	if err := keyring.Set(keyringService, "registry.example.com", "from-keychain"); err != nil {
		t.Fatal(err)
	}

	removed, err := DeleteToken("registry.example.com")
	if err != nil || !removed {
		t.Fatalf("got %v, %v", removed, err)
	}
	if _, err := keyring.Get(keyringService, "registry.example.com"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("keychain still holds the token: %v", err)
	}
	if got, _ := TokenForURL("https://registry.example.com/"); got != "" {
		t.Fatalf("got %q after logout", got)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "registry.example.com") || !strings.Contains(string(raw), "other.example.com") {
		t.Fatalf("auth file holds %s", raw)
	}

	removed, err = DeleteToken("registry.example.com")
	if err != nil || removed {
		t.Fatalf("second logout got %v, %v", removed, err)
	}
}

func TestDeleteTokenWithoutKeychain(t *testing.T) {
	isolate(t)
	noKeychain(t)
	if _, err := SaveToken("registry.example.com", "from-file"); err != nil {
		t.Fatal(err)
	}
	if removed, err := DeleteToken("registry.example.com"); err != nil || !removed {
		t.Fatalf("got %v, %v", removed, err)
	}
	if _, err := DeleteToken("registry.example.com"); err == nil {
		t.Fatal("got no error with neither a token nor a keychain")
	}
}

func TestHostKeepsPortAndLowersCase(t *testing.T) {
	for in, want := range map[string]string{
		"https://Registry.Example.com":        "registry.example.com",
		"https://registry.example.com:8443/x": "registry.example.com:8443",
		"http://127.0.0.1:8080":               "127.0.0.1:8080",
	} {
		if got, err := Host(in); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := Host("registry.example.com"); err == nil {
		t.Error("a url without scheme got a host")
	}
}
