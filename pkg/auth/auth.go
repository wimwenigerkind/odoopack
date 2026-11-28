package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/viper"
	"github.com/zalando/go-keyring"
)

type authConfig struct {
	Bearer map[string]string `json:"bearer"`
}

// TokenForURL returns the bearer token for the host of rawURL, or "" when
// there is none. ODOOPACK_AUTH comes first, so that CI does not depend on what
// a login stored, then the keychain, then the file login falls back to. A value
// that does not parse is an error rather than no token, so that a typo does not
// surface as a confusing 401 or 404 from the registry.
func TokenForURL(rawURL string) (string, error) {
	token, err := envToken(rawURL)
	if err != nil || token != "" {
		return token, err
	}
	host, err := Host(rawURL)
	if err != nil {
		return "", nil
	}
	// An unavailable keychain is not an error: the token may be in the file.
	if token, err := keyring.Get(keyringService, host); err == nil && token != "" {
		return token, nil
	}
	return fileToken(host)
}

func envToken(rawURL string) (string, error) {
	raw := viper.GetString("auth")
	if raw == "" {
		return "", nil
	}
	cfg, err := decode(raw)
	if err != nil {
		return "", invalid(err)
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "", nil
	}
	candidates := []string{
		u.Host,
		u.Scheme + "://" + u.Host,
	}
	for _, k := range candidates {
		if v, ok := cfg.Bearer[k]; ok && v != "" {
			return v, nil
		}
	}
	return "", nil
}

func decode(raw string) (authConfig, error) {
	var cfg authConfig
	// Unknown fields are refused so that a misspelled "bearer" is noticed.
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return authConfig{}, err
	}
	if dec.More() {
		return authConfig{}, errors.New("unexpected data after the JSON object")
	}
	return cfg, nil
}

func invalid(err error) error {
	return fmt.Errorf(`ODOOPACK_AUTH is not valid, expected {"bearer":{"<host>":"<token>"}}: %w`, err)
}

// Host is the key a login is stored under: the host of rawURL with a
// non-default port, in lower case.
func Host(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "", errors.New("not a registry url, expected https://<host>")
	}
	return strings.ToLower(u.Host), nil
}
