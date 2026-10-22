package database

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AnalyticsRole is the login role of the analytics module (migration 00008).
const AnalyticsRole = "atlas_analytics"

// SetAnalyticsPassword sets the password of the analytics module's login
// role. An empty password disables the login: the variable that holds it is
// the only source of truth, re-applied at every start.
func SetAnalyticsPassword(ctx context.Context, pool *pgxpool.Pool, password string) error {
	stmt := "ALTER ROLE " + AnalyticsRole + " PASSWORD NULL"
	if password != "" {
		verifier, err := scramVerifier(password)
		if err != nil {
			return fmt.Errorf("analytics password: %w", err)
		}
		// ALTER ROLE takes no bind parameter. Sending the SCRAM verifier
		// rather than the password keeps the latter out of the server's logs;
		// the verifier is base64 and '$' only, safe inside quotes.
		stmt = "ALTER ROLE " + AnalyticsRole + " PASSWORD '" + verifier + "'"
	}
	if _, err := pool.Exec(ctx, stmt); err != nil {
		return fmt.Errorf("analytics password: %w", err)
	}
	return nil
}

// scramVerifier returns the SCRAM-SHA-256 verifier PostgreSQL stores for a
// password (RFC 5802, RFC 7677), in the format of pg_authid.rolpassword.
func scramVerifier(password string) (string, error) {
	const iterations = 4096
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", err
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac(salted, "Client Key"))
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s",
		iterations, b64(salt), b64(stored[:]), b64(mac(salted, "Server Key"))), nil
}
