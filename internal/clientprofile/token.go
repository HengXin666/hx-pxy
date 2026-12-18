package clientprofile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TokenFileName is the local bearer token file in the data directory
// (CLIENT_API §1).
const TokenFileName = "client-token"

// EnsureToken returns the local client token, creating a 32-byte random hex
// token with mode 0600 on first start. A token file with looser permissions
// is tightened rather than trusted as is.
func EnsureToken(dataDirectory string) (string, error) {
	path := filepath.Join(dataDirectory, TokenFileName)
	raw, err := os.ReadFile(path)
	if err == nil {
		token := strings.TrimSpace(string(raw))
		if len(token) != 64 {
			return "", fmt.Errorf("client token file %s is malformed", path)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return "", fmt.Errorf("secure client token file: %w", err)
		}
		return token, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read client token file: %w", err)
	}
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", fmt.Errorf("generate client token: %w", err)
	}
	token := hex.EncodeToString(data[:])
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("create client token file: %w", err)
	}
	if _, err := file.WriteString(token + "\n"); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("write client token file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close client token file: %w", err)
	}
	return token, nil
}
