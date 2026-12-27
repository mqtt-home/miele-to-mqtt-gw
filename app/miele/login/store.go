package login

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// storedToken is the content of miele.token-file.
type storedToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	ExpiresIn    int       `json:"expires_in,omitempty"`
	// RefreshExpiresAt is left out when the provider did not say.
	RefreshExpiresAt time.Time `json:"refresh_expires_at,omitzero"`
}

// loadTokenFile returns nil without an error when there is no file yet.
func loadTokenFile(path string) (*Token, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored storedToken
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, err
	}
	if stored.AccessToken == "" && stored.RefreshToken == "" {
		return nil, nil
	}
	return &Token{
		AccessToken:  stored.AccessToken,
		RefreshToken: stored.RefreshToken,
		TokenType:    "Bearer",
		ExpiresAt:    stored.ExpiresAt,
		Lifetime:     time.Duration(stored.ExpiresIn) * time.Second,

		RefreshExpiresAt: stored.RefreshExpiresAt,
	}, nil
}

// saveTokenFile replaces the file in one step, readable by the owner only:
// the refresh token is as good as the password.
func saveTokenFile(path string, t *Token) error {
	data, err := json.MarshalIndent(storedToken{
		AccessToken:  t.AccessToken,
		RefreshToken: t.RefreshToken,
		ExpiresAt:    t.ExpiresAt.UTC(),
		ExpiresIn:    int(t.Lifetime / time.Second),

		RefreshExpiresAt: t.RefreshExpiresAt.UTC(),
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
