package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalidToken = errors.New("invalid access token")
	ErrExpiredToken = errors.New("expired access token")
)

// AccessClaims represents verified claims extracted from an access JWT.
type AccessClaims struct {
	UserID             uuid.UUID
	TokenID            string
	Issuer             string
	Audience           string
	IsPlatformOperator bool
	IssuedAt           time.Time
	ExpiresAt          time.Time
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type jwtPayload struct {
	Sub        string `json:"sub"`
	Jti        string `json:"jti"`
	Iss        string `json:"iss"`
	Aud        string `json:"aud"`
	Iat        int64  `json:"iat"`
	Exp        int64  `json:"exp"`
	PlatformOp bool   `json:"platform_op,omitempty"`
}

// JWTManager issues and verifies HS256 access tokens.
type JWTManager struct {
	signingKey []byte
	issuer     string
	audience   string
	ttl        time.Duration
	now        func() time.Time
}

// NewJWTManager creates a JWTManager. signingKey must be at least 32 bytes.
func NewJWTManager(signingKey []byte, issuer, audience string, ttl time.Duration) (*JWTManager, error) {
	if len(signingKey) < 32 {
		return nil, fmt.Errorf("signing key must be at least 32 bytes")
	}
	return &JWTManager{
		signingKey: append([]byte(nil), signingKey...),
		issuer:     issuer,
		audience:   audience,
		ttl:        ttl,
		now:        time.Now,
	}, nil
}

// Issue creates a signed HS256 JWT for the given user.
func (m *JWTManager) Issue(userID uuid.UUID, isPlatformOperator bool) (string, time.Time, error) {
	now := m.now().UTC()
	exp := now.Add(m.ttl)

	headerBytes, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", time.Time{}, err
	}
	payloadBytes, err := json.Marshal(jwtPayload{
		Sub:        userID.String(),
		Jti:        uuid.NewString(),
		Iss:        m.issuer,
		Aud:        m.audience,
		Iat:        now.Unix(),
		Exp:        exp.Unix(),
		PlatformOp: isPlatformOperator,
	})
	if err != nil {
		return "", time.Time{}, err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := m.sign(signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), exp, nil
}

// Verify validates signature, algorithm, issuer, audience, and expiration.
func (m *JWTManager) Verify(token string) (AccessClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return AccessClaims{}, ErrInvalidToken
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return AccessClaims{}, ErrInvalidToken
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" || hdr.Typ != "JWT" {
		return AccessClaims{}, ErrInvalidToken
	}

	signingInput := parts[0] + "." + parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return AccessClaims{}, ErrInvalidToken
	}
	expectedSig := m.sign(signingInput)
	if !hmac.Equal(sig, expectedSig) {
		return AccessClaims{}, ErrInvalidToken
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return AccessClaims{}, ErrInvalidToken
	}
	var p jwtPayload
	if err := json.Unmarshal(payloadBytes, &p); err != nil {
		return AccessClaims{}, ErrInvalidToken
	}

	if p.Iss != m.issuer || p.Aud != m.audience {
		return AccessClaims{}, ErrInvalidToken
	}

	now := m.now().UTC().Unix()
	if p.Exp <= now {
		return AccessClaims{}, ErrExpiredToken
	}

	uid, err := uuid.Parse(p.Sub)
	if err != nil {
		return AccessClaims{}, ErrInvalidToken
	}

	return AccessClaims{
		UserID:             uid,
		TokenID:            p.Jti,
		Issuer:             p.Iss,
		Audience:           p.Aud,
		IsPlatformOperator: p.PlatformOp,
		IssuedAt:           time.Unix(p.Iat, 0).UTC(),
		ExpiresAt:          time.Unix(p.Exp, 0).UTC(),
	}, nil
}

func (m *JWTManager) sign(input string) []byte {
	mac := hmac.New(sha256.New, m.signingKey)
	mac.Write([]byte(input))
	return mac.Sum(nil)
}
