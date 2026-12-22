package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// TokenExpiry is when one of the tokens kamar reaches GitHub with ends: the one for Owner's repositories, kamar's own
// when it is empty, kept in File. At is zero for a token that does not end, and Err why GitHub did not say.
type TokenExpiry struct {
	Owner string
	File  string
	At    time.Time
	Err   error
}

// expiryHeader is how GitHub says, in each answer to a token the user created, when it ends.
const expiryHeader = "GitHub-Authentication-Token-Expiration"

// TokenExpiries are when the tokens kamar has end: GitHub says it of those the user created, and kamar kept it of what
// renews its app's, which each renewal puts off.
func TokenExpiries(ctx context.Context) []TokenExpiry {
	var out []TokenExpiry
	if u, ok := ReadUser(); ok {
		if path, err := userFile(); err == nil {
			out = append(out, TokenExpiry{File: path, At: u.RefreshExpires})
		}
	}
	for _, owner := range append([]string{""}, Owners()...) {
		path, err := TokenFile()
		if owner != "" {
			path, err = TokenFileFor(owner)
		}
		if err != nil {
			continue
		}
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		e := TokenExpiry{Owner: owner, File: path}
		var token string
		if token, e.Err = ReadToken(path); e.Err == nil {
			e.At, e.Err = Client{Token: token, API: Endpoints.API}.Expires(ctx)
		}
		out = append(out, e)
	}
	return out
}

// Expires is when GitHub says the client's token ends, zero when it does not.
func (c Client) Expires(ctx context.Context) (time.Time, error) {
	noted := &noteHeader{}
	c.HTTP = &http.Client{Timeout: 30 * time.Second, Transport: noted}
	if _, err := c.User(ctx); err != nil {
		return time.Time{}, err
	}
	said := strings.TrimSpace(noted.value)
	if said == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700"} {
		if at, err := time.Parse(layout, said); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("github: the token ends on %q, which kamar cannot read", said)
}

// noteHeader keeps the expiryHeader of the last answer.
type noteHeader struct{ value string }

func (n *noteHeader) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(req)
	if err == nil {
		n.value = res.Header.Get(expiryHeader)
	}
	return res, err
}
