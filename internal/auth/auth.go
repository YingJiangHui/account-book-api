package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"account-book-api/internal/config"
	"account-book-api/internal/httpx"

	"github.com/golang-jwt/jwt/v5"
)

type Verifier struct {
	settings config.Settings
	client   *http.Client

	mu        sync.Mutex
	keys      map[string]any
	fetchedAt time.Time
}

func NewVerifier(settings config.Settings) *Verifier {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	return &Verifier{
		settings: settings,
		client:   &http.Client{Timeout: 15 * time.Second, Transport: transport},
		keys:     map[string]any{},
	}
}

func (v *Verifier) Verify(ctx context.Context, token string) (map[string]any, error) {
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		key, err := v.lookupKey(ctx, kid)
		if err != nil {
			return nil, err
		}
		return key, nil
	}, jwt.WithValidMethods([]string{"RS256", "ES256", "ES384", "ES512"}), jwt.WithAudience(v.settings.LogtoAudience), jwt.WithExpirationRequired())
	if err != nil || parsed == nil || !parsed.Valid {
		if err != nil {
			return nil, httpx.Unauthorized("Invalid token: " + err.Error())
		}
		return nil, httpx.Unauthorized("Unable to verify token")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return nil, httpx.Unauthorized("Invalid token: claims")
	}
	if !issuerOK(fmt.Sprint(claims["iss"]), v.settings.Issuers()) {
		return nil, httpx.Unauthorized("Invalid token: issuer")
	}
	sub, _ := claims["sub"].(string)
	if strings.TrimSpace(sub) == "" {
		return nil, httpx.Unauthorized("Invalid token: missing sub")
	}
	out := map[string]any{}
	for k, val := range claims {
		out[k] = val
	}
	if ExtractEmail(out) == "" {
		if email := v.fetchEmail(ctx, token); email != "" {
			out["email"] = email
		}
	}
	return out, nil
}

func issuerOK(iss string, allowed []string) bool {
	iss = strings.TrimRight(iss, "/")
	for _, item := range allowed {
		if strings.TrimRight(item, "/") == iss {
			return true
		}
	}
	return false
}

func ExtractEmail(claims map[string]any) string {
	if email, ok := claims["email"].(string); ok && strings.TrimSpace(email) != "" {
		return strings.ToLower(strings.TrimSpace(email))
	}
	if emails, ok := claims["emails"].([]any); ok && len(emails) > 0 {
		if first, ok := emails[0].(string); ok {
			return strings.ToLower(strings.TrimSpace(first))
		}
	}
	return ""
}

func (v *Verifier) fetchEmail(ctx context.Context, token string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.settings.LogtoFetchEndpoint()+"/oidc/me", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := v.client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ""
	}
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return ""
	}
	email, _ := body["email"].(string)
	return strings.ToLower(strings.TrimSpace(email))
}

func (v *Verifier) lookupKey(ctx context.Context, kid string) (any, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if time.Since(v.fetchedAt) > time.Hour || len(v.keys) == 0 {
		if err := v.refreshLocked(ctx); err != nil {
			return nil, err
		}
	}
	if kid != "" {
		if key, ok := v.keys[kid]; ok {
			return key, nil
		}
	}
	for _, key := range v.keys {
		return key, nil
	}
	return nil, fmt.Errorf("jwks key not found")
}

func (v *Verifier) refreshLocked(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.settings.JWKSURL(), nil)
	if err != nil {
		return err
	}
	res, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	var doc struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return err
	}
	keys := map[string]any{}
	for _, item := range doc.Keys {
		kid, _ := item["kid"].(string)
		kty, _ := item["kty"].(string)
		switch kty {
		case "RSA":
			pub, err := rsaFromJWK(item)
			if err != nil {
				continue
			}
			keys[kid] = pub
		case "EC":
			pub, err := ecFromJWK(item)
			if err != nil {
				continue
			}
			keys[kid] = pub
		}
	}
	if len(keys) == 0 {
		return fmt.Errorf("empty jwks")
	}
	v.keys = keys
	v.fetchedAt = time.Now()
	return nil
}

func ecFromJWK(item map[string]any) (*ecdsa.PublicKey, error) {
	crv, _ := item["crv"].(string)
	xStr, _ := item["x"].(string)
	yStr, _ := item["y"].(string)
	xb, err := base64.RawURLEncoding.DecodeString(xStr)
	if err != nil {
		return nil, err
	}
	yb, err := base64.RawURLEncoding.DecodeString(yStr)
	if err != nil {
		return nil, err
	}
	var curve elliptic.Curve
	switch crv {
	case "P-256":
		curve = elliptic.P256()
	case "P-384":
		curve = elliptic.P384()
	case "P-521":
		curve = elliptic.P521()
	default:
		return nil, fmt.Errorf("unsupported curve %s", crv)
	}
	return &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}, nil
}

func rsaFromJWK(item map[string]any) (*rsa.PublicKey, error) {
	nStr, _ := item["n"].(string)
	eStr, _ := item["e"].(string)
	nb, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, err
	}
	eb, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, err
	}
	var eInt int
	for _, b := range eb {
		eInt = eInt<<8 + int(b)
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: eInt}, nil
}
