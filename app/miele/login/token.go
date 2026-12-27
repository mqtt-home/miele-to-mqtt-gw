package login

import "time"

// TokenResult is the wire shape returned by Miele's /thirdparty/token.
type TokenResult struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	// RefreshExpiresIn is only sent by the current provider.
	RefreshExpiresIn int `json:"refresh_expires_in"`
}

// Token is the in-process token, with an absolute expiry derived from
// ExpiresIn at the time the token was minted.
type Token struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	ExpiresAt    time.Time
	// Lifetime is how long the token was valid when it was issued; zero when
	// unknown (a token recovered from the config).
	Lifetime time.Duration
	// RefreshExpiresAt is when the refresh token ends and the user has to log
	// in again; zero when the provider did not say.
	RefreshExpiresAt time.Time
}

// Convert turns a freshly-fetched TokenResult into a Token using now as the
// reference time for expiry computation.
func Convert(r TokenResult, now time.Time) Token {
	t := Token{
		AccessToken:  r.AccessToken,
		RefreshToken: r.RefreshToken,
		TokenType:    r.TokenType,
		ExpiresAt:    now.Add(time.Duration(r.ExpiresIn) * time.Second),
		Lifetime:     time.Duration(r.ExpiresIn) * time.Second,
	}
	if r.RefreshExpiresIn > 0 {
		t.RefreshExpiresAt = now.Add(time.Duration(r.RefreshExpiresIn) * time.Second)
	}
	return t
}

// NeedsRefresh returns true when the token is about to expire (or already
// has). The tokens of the legacy provider live for 30 days and are renewed a
// day ahead, as in lib/miele/login/login.ts:needsRefresh. The tokens of the
// current provider live for one hour: a day ahead would mean "always", so
// those are renewed in the last sixth of their life (10 minutes).
func NeedsRefresh(t *Token, now time.Time) bool {
	if t == nil {
		return false
	}
	margin := 24 * time.Hour
	if t.Lifetime > 0 && t.Lifetime < 48*time.Hour {
		margin = t.Lifetime / 6
	}
	return !t.ExpiresAt.After(now.Add(margin))
}
