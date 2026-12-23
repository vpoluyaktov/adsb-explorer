package auth

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"

	"golang.org/x/crypto/bcrypt"
)

const (
	// Username is the only account name.
	Username = "admin"
	// RoleAdmin is the only role.
	RoleAdmin = "admin"

	// CredentialsFile holds the username, role and password hash.
	CredentialsFile = "auth.json"
	// PasswordFile holds the generated plain-text password.
	PasswordFile = "initial-password.txt"

	passwordLength   = 20
	passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
)

type credentials struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	Hash     string `json:"hash"`
}

func loadCredentials(dataDir string) (credentials, error) {
	var c credentials
	data, err := os.ReadFile(filepath.Join(dataDir, CredentialsFile))
	if err != nil {
		return c, fmt.Errorf("read credentials: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", CredentialsFile, err)
	}
	if c.Username == "" || c.Role == "" {
		return c, fmt.Errorf("%s: missing username or role", CredentialsFile)
	}
	if _, err := bcrypt.Cost([]byte(c.Hash)); err != nil {
		return c, fmt.Errorf("%s: invalid password hash: %w", CredentialsFile, err)
	}
	return c, nil
}

func prepareDataDir(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return fmt.Errorf("restrict data dir: %w", err)
	}
	return nil
}

func generateCredentials(dataDir string, cost int) (string, error) {
	password, err := generatePassword()
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	data, err := json.Marshal(credentials{Username: Username, Role: RoleAdmin, Hash: string(hash)})
	if err != nil {
		return "", fmt.Errorf("encode credentials: %w", err)
	}
	passwordPath := filepath.Join(dataDir, PasswordFile)
	// The password file goes first: a stored hash must never lack its password.
	if err := writePrivate(passwordPath, []byte(password+"\n")); err != nil {
		return "", err
	}
	if err := writePrivate(filepath.Join(dataDir, CredentialsFile), data); err != nil {
		return "", err
	}
	return passwordPath, nil
}

func generatePassword() (string, error) {
	out := make([]byte, passwordLength)
	size := big.NewInt(int64(len(passwordAlphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, size)
		if err != nil {
			return "", fmt.Errorf("generate password: %w", err)
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out), nil
}

// writePrivate atomically replaces path with a 0600 file.
func writePrivate(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			if rerr := os.Remove(tmp.Name()); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				err = errors.Join(err, rerr)
			}
		}
	}()
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Chmod(0o600), tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
