package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

const keyringService = "odoopack"

// configDir is a variable so that tests can point the file elsewhere.
var configDir = os.UserConfigDir

// Fallback says that a token went to the file because the keychain failed.
type Fallback struct {
	File  string
	Cause error
}

// SaveToken stores token for host in the keychain, or in the auth file when
// no keychain is available. It returns where the token went in that case.
func SaveToken(host, token string) (*Fallback, error) {
	keychainErr := keyring.Set(keyringService, host, token)
	if keychainErr == nil {
		// A token left in the file from an earlier fallback is stale now. The
		// keychain wins the lookup, so failing to remove it is not fatal.
		_, _ = removeFromFile(host)
		return nil, nil
	}
	path, err := authFile()
	if err != nil {
		return nil, err
	}
	cfg, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if cfg.Bearer == nil {
		cfg.Bearer = map[string]string{}
	}
	cfg.Bearer[host] = token
	if err := writeFile(path, cfg); err != nil {
		return nil, err
	}
	return &Fallback{File: path, Cause: keychainErr}, nil
}

// DeleteToken removes the token for host from the keychain and the auth file
// and reports whether there was one.
func DeleteToken(host string) (bool, error) {
	keychainErr := keyring.Delete(keyringService, host)
	inKeychain := keychainErr == nil
	inFile, err := removeFromFile(host)
	if err != nil {
		return inKeychain, err
	}
	if !inKeychain && !inFile && keychainErr != nil && !errors.Is(keychainErr, keyring.ErrNotFound) {
		return false, fmt.Errorf("the keychain is not available: %w", keychainErr)
	}
	return inKeychain || inFile, nil
}

func fileToken(host string) (string, error) {
	path, err := authFile()
	if err != nil {
		return "", nil
	}
	cfg, err := readFile(path)
	if err != nil {
		return "", err
	}
	return cfg.Bearer[host], nil
}

func removeFromFile(host string) (bool, error) {
	path, err := authFile()
	if err != nil {
		return false, nil
	}
	cfg, err := readFile(path)
	if err != nil {
		return false, err
	}
	if _, ok := cfg.Bearer[host]; !ok {
		return false, nil
	}
	delete(cfg.Bearer, host)
	return true, writeFile(path, cfg)
}

func authFile() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "odoopack", "auth.json"), nil
}

func readFile(path string) (authConfig, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return authConfig{}, nil
	}
	if err != nil {
		return authConfig{}, err
	}
	cfg, err := decode(string(raw))
	if err != nil {
		return authConfig{}, fmt.Errorf(`%s is not valid, expected {"bearer":{"<host>":"<token>"}}: %w`, path, err)
	}
	return cfg, nil
}

// writeFile replaces the file through a rename, so that an interrupted write
// cannot leave a truncated file, and CreateTemp gives it mode 0600.
func writeFile(path string, cfg authConfig) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".auth-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
