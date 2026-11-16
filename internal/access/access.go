// Package access lets through only the requests that came through Cloudflare Access, by the token Access signs for
// each one, so that kamar stays closed even if the tunnel in front of it is ever left open.
package access

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Verifier checks the tokens of one Access application: Team is the team's domain, such as
// "acme.cloudflareaccess.com", and AUD the application's audience tag.
type Verifier struct {
	Team string
	AUD  string
	// Emails, when set, are the only people let in, by the email Access signed, whatever its policy says; Services,
	// the only service tokens, by their client id, such as those of the user's computers. With neither, Access's
	// policy alone decides.
	Emails   []string
	Services []string
	Client   *http.Client
	Now      func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

// leeway is how far the clocks of Cloudflare and of this machine may differ.
const leeway = time.Minute

// Header is where Access puts its token on every request it lets through.
const Header = "Cf-Access-Jwt-Assertion"

// Identity is who Access let in: a person, by the email Access signed, or a service token, by its client id.
type Identity struct {
	Email   string
	Service string
}

// Person says whether a person signed in, rather than a service token.
func (i Identity) Person() bool { return i.Email != "" }

type identityKey struct{}

// WithIdentity is ctx saying Access let in id, as Handler says it for each request.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// From is who Access let in for the request ctx belongs to, when Access stands in front of kamar.
func From(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// Handler answers 403 to a request that Access did not let through, and hands the others to next, saying who Access
// let in.
func (v *Verifier) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := v.Verify(r.Context(), token(r))
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "kamar answers only through Cloudflare Access: " + err.Error()})
			return
		}
		next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
	})
}

func token(r *http.Request) string {
	if t := r.Header.Get(Header); t != "" {
		return t
	}
	if c, err := r.Cookie("CF_Authorization"); err == nil {
		return c.Value
	}
	return ""
}

type header struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type claims struct {
	Aud   audience `json:"aud"`
	Iss   string   `json:"iss"`
	Exp   int64    `json:"exp"`
	Nbf   int64    `json:"nbf"`
	Email string   `json:"email"`
	// CommonName is a service token's client id, in the tokens Access signs for one.
	CommonName string `json:"common_name"`
}

// audience is a token's aud, which may be one string or a list.
type audience []string

func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

// Check says why a token is not one Access signed for this application now, or nil when it is.
func (v *Verifier) Check(ctx context.Context, tok string) error {
	_, err := v.Verify(ctx, tok)
	return err
}

// Verify is who a token Access signed for this application says Access let in, or why it is not such a token.
func (v *Verifier) Verify(ctx context.Context, tok string) (Identity, error) {
	if tok == "" {
		return Identity{}, errors.New("the request has no Access token")
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return Identity{}, errors.New("the Access token is malformed")
	}
	var h header
	if err := part(parts[0], &h); err != nil {
		return Identity{}, err
	}
	if h.Alg != "RS256" {
		return Identity{}, fmt.Errorf("the Access token is signed with %q, not RS256", h.Alg)
	}
	key, err := v.key(ctx, h.Kid)
	if err != nil {
		return Identity{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Identity{}, errors.New("the Access token's signature is malformed")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return Identity{}, errors.New("the Access token's signature is not Cloudflare's")
	}
	var c claims
	if err := part(parts[1], &c); err != nil {
		return Identity{}, err
	}
	now := v.now()
	switch {
	case !slices.Contains(c.Aud, v.AUD):
		return Identity{}, errors.New("the Access token is for another application")
	case c.Iss != "https://"+v.Team:
		return Identity{}, errors.New("the Access token is from another team")
	case c.Exp == 0 || now.After(time.Unix(c.Exp, 0).Add(leeway)):
		return Identity{}, errors.New("the Access token expired")
	case c.Nbf != 0 && now.Add(leeway).Before(time.Unix(c.Nbf, 0)):
		return Identity{}, errors.New("the Access token is not valid yet")
	case (len(v.Emails) > 0 || len(v.Services) > 0) && !v.lets(c):
		return Identity{}, errors.New("the Access token is someone else's")
	}
	id := Identity{Service: c.CommonName}
	if len(v.Emails) == 0 || v.letsEmail(c.Email) {
		id.Email = c.Email
	}
	return id, nil
}

func (v *Verifier) lets(c claims) bool {
	return v.letsEmail(c.Email) || (c.CommonName != "" && slices.Contains(v.Services, c.CommonName))
}

func (v *Verifier) letsEmail(email string) bool {
	return email != "" && slices.ContainsFunc(v.Emails, func(e string) bool { return strings.EqualFold(strings.TrimSpace(e), email) })
}

func part(s string, into any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return errors.New("the Access token is malformed")
	}
	if err := json.Unmarshal(b, into); err != nil {
		return errors.New("the Access token is malformed")
	}
	return nil
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// key returns the team's public key by its id, fetching the team's keys when it does not have that one, at most
// once a minute, since Cloudflare rotates them.
func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	if !v.fetched.IsZero() && v.now().Sub(v.fetched) < time.Minute {
		return nil, errors.New("the Access token is signed with a key the team does not have")
	}
	keys, err := v.fetch(ctx)
	v.fetched = v.now()
	if err != nil {
		return nil, fmt.Errorf("could not read the team's Access keys: %w", err)
	}
	v.keys = keys
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("the Access token is signed with a key the team does not have")
}

func (v *Verifier) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+v.Team+"/cdn-cgi/access/certs", nil)
	if err != nil {
		return nil, err
	}
	client := v.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", v.Team, res.Status)
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(res.Body).Decode(&set); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) > 4 {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return nil, errors.New("it has no RSA keys")
	}
	return keys, nil
}
