// Package secretproxy keeps the value of a secret from the processes that use it: they get a marker instead, and a
// proxy on this computer puts the value in its place, only in the secret's header and on requests to its hosts.
package secretproxy

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// DefaultHeader is the header a secret with hosts goes in when none is set.
const DefaultHeader = "Authorization: Bearer"

// Use is where the secret Name goes: the hosts whose requests carry it and the header it goes in, as a header's name,
// such as x-api-key, or with the scheme before the value, as Authorization: Bearer. A host is a name, reached by HTTPS
// on port 443 unless it says another port; http:// before it has the secret go to it unencrypted.
type Use struct {
	Name   string   `yaml:"name" json:"name"`
	Hosts  []string `yaml:"hosts" json:"hosts"`
	Header string   `yaml:"header,omitempty" json:"header,omitempty"`
}

// Secret is a secret with hosts and its value, as whoever starts the proxy gets it.
type Secret struct {
	Use
	Value string `json:"value"`
}

var hostRE = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_.-]*[a-z0-9_])?$`)

// headerRE is a header's name and, after a colon, the scheme before the value.
var headerRE = regexp.MustCompile(`^([A-Za-z0-9!#$%&'*+.^_|~-]+)(?:\s*:\s*([A-Za-z0-9._-]+))?$`)

// target is a host as the proxy tells it from others: scheme://name:port, in lower case.
func target(scheme, host string) (string, error) {
	name, port := host, ""
	if h, p, err := net.SplitHostPort(host); err == nil {
		name, port = h, p
	}
	name = strings.ToLower(strings.TrimSuffix(strings.Trim(name, "[]"), "."))
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	if name == "" || port == "" || !hostRE.MatchString(name) && net.ParseIP(name) == nil {
		return "", fmt.Errorf("%q is not a host", host)
	}
	return scheme + "://" + net.JoinHostPort(name, port), nil
}

// place is a target as the user writes it.
func place(target string) string {
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	switch {
	case u.Scheme == "https" && u.Port() == "443":
		return u.Hostname()
	case u.Scheme == "https":
		return u.Host
	case u.Port() == "80":
		return "http://" + u.Hostname()
	}
	return target
}

// ParseHost is a host of a secret as the proxy compares it.
func ParseHost(host string) (string, error) {
	h, scheme := strings.TrimSpace(host), "https"
	if strings.Contains(h, "*") {
		return "", fmt.Errorf("%q: name each host whole, with no *", host)
	}
	if rest, ok := strings.CutPrefix(h, "http://"); ok {
		h, scheme = rest, "http"
	} else {
		h = strings.TrimPrefix(h, "https://")
	}
	h = strings.TrimSuffix(h, "/")
	if strings.Contains(h, "/") {
		return "", fmt.Errorf("%q is not a host: leave out the path", host)
	}
	return target(scheme, h)
}

func parseHeader(header string) (name, scheme string, err error) {
	if strings.TrimSpace(header) == "" {
		header = DefaultHeader
	}
	m := headerRE.FindStringSubmatch(strings.TrimSpace(header))
	if m == nil {
		return "", "", fmt.Errorf("%q is not a header: write its name, such as x-api-key, or its name and scheme, as %s", header, DefaultHeader)
	}
	if n := http.CanonicalHeaderKey(m[1]); slices.Contains([]string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Proxy-Authorization"}, n) {
		return "", "", fmt.Errorf("a secret cannot go in the header %s", n)
	}
	return http.CanonicalHeaderKey(m[1]), m[2], nil
}

// Check says what is wrong with where a secret goes, if anything.
func (u Use) Check() error {
	if len(u.Hosts) == 0 {
		return errors.New("it has no hosts")
	}
	for _, h := range u.Hosts {
		if _, err := ParseHost(h); err != nil {
			return err
		}
	}
	_, _, err := parseHeader(u.Header)
	return err
}

// Split parts a repository's secrets, name to value, into those a run gets as they are and those with hosts.
func Split(values map[string]string, uses []Use) (plain map[string]string, hosted []Secret) {
	if len(values) == 0 {
		return values, nil
	}
	plain = map[string]string{}
	for name, value := range values {
		if i := slices.IndexFunc(uses, func(u Use) bool { return u.Name == name }); i >= 0 {
			hosted = append(hosted, Secret{Use: uses[i], Value: value})
		} else {
			plain[name] = value
		}
	}
	slices.SortFunc(hosted, func(a, b Secret) int { return strings.Compare(a.Name, b.Name) })
	return plain, hosted
}

// swap is a header's value with any of the markers changed for the secret, when it is written with the secret's scheme.
func swap(got, scheme, value string, markers []string) string {
	if scheme == "" {
		for _, m := range markers {
			got = strings.ReplaceAll(got, m, value)
		}
		return got
	}
	said, rest, ok := strings.Cut(got, " ")
	if !ok || !strings.EqualFold(said, scheme) {
		return got
	}
	rest = strings.TrimSpace(rest)
	if strings.EqualFold(scheme, "Basic") {
		plain, err := base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return got
		}
		return said + " " + base64.StdEncoding.EncodeToString([]byte(swap(string(plain), "", value, markers)))
	}
	if slices.Contains(markers, rest) {
		return said + " " + value
	}
	return got
}
