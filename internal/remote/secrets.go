package remote

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/17tayyy/kamar/internal/vault"
)

// SetSecret keeps a secret of one of the server's repositories, or forgets it when remove is set.
func (c Client) SetSecret(ctx context.Context, repo, name, value string, remove bool) error {
	return c.post(ctx, "/api/secrets", map[string]any{"repo": repo, "name": name, "value": value, "delete": remove}, nil)
}

// SetSecretHosts keeps the hosts and the header a secret goes in, and its value too unless it is empty.
func (c Client) SetSecretHosts(ctx context.Context, repo, name, value string, hosts []string, header string) error {
	var kept struct {
		Hosts *[]string `json:"hosts"`
	}
	if err := c.post(ctx, "/api/secrets", map[string]any{"repo": repo, "name": name, "value": value, "hosts": hosts, "header": header}, &kept); err != nil {
		return err
	}
	if len(hosts) > 0 && (kept.Hosts == nil || len(*kept.Hosts) == 0) {
		return errors.New("kamar's server is older than the hosts of secrets and kept none: update it")
	}
	return nil
}

// Secrets names the secrets the server keeps for a repository, without their values.
func (c Client) Secrets(ctx context.Context, repo string) ([]vault.Secret, error) {
	var out []vault.Secret
	_, err := c.do(ctx, http.MethodGet, "/api/secrets?"+url.Values{"repo": {repo}}.Encode(), "", nil, &out)
	return out, err
}

// HasHosts says whether the server's kamar.yaml gives hosts to any secret of a repository. A server older than them, which
// does not know the question, gives none.
func (c Client) HasHosts(ctx context.Context, repo string) (bool, error) {
	var out struct {
		Hosts bool `json:"hosts"`
	}
	status, err := c.do(ctx, http.MethodGet, "/api/secrets/hosts?"+url.Values{"repo": {repo}}.Encode(), "", nil, &out)
	if status == http.StatusNotFound {
		return false, nil
	}
	return out.Hosts, err
}

// SaveKey keeps one of the server's keys, which it checks first, or removes it when remove is set.
func (c Client) SaveKey(ctx context.Context, name, key string, remove bool) error {
	return c.post(ctx, "/api/settings/keys", map[string]any{"name": name, "key": key, "remove": remove}, nil)
}

// GiveTaskSecret gives a task the secret it waits for, which has it go on.
func (c Client) GiveTaskSecret(ctx context.Context, id, name, value string) error {
	return c.post(ctx, "/api/tasks/"+url.PathEscape(id)+"/secret", map[string]any{"name": name, "value": value}, nil)
}
