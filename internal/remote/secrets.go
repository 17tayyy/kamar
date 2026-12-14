package remote

import (
	"context"
	"net/http"
	"net/url"

	"github.com/17tayyy/kamar/internal/vault"
)

// SetSecret keeps a secret of one of the server's repositories, or forgets it when remove is set.
func (c Client) SetSecret(ctx context.Context, repo, name, value string, remove bool) error {
	return c.post(ctx, "/api/secrets", map[string]any{"repo": repo, "name": name, "value": value, "delete": remove}, nil)
}

// Secrets names the secrets the server keeps for a repository, without their values.
func (c Client) Secrets(ctx context.Context, repo string) ([]vault.Secret, error) {
	var out []vault.Secret
	_, err := c.do(ctx, http.MethodGet, "/api/secrets?"+url.Values{"repo": {repo}}.Encode(), "", nil, &out)
	return out, err
}

// SaveKey keeps one of the server's keys, which it checks first, or removes it when remove is set.
func (c Client) SaveKey(ctx context.Context, name, key string, remove bool) error {
	return c.post(ctx, "/api/settings/keys", map[string]any{"name": name, "key": key, "remove": remove}, nil)
}

// GiveTaskSecret gives a task the secret it waits for, which has it go on.
func (c Client) GiveTaskSecret(ctx context.Context, id, name, value string) error {
	return c.post(ctx, "/api/tasks/"+url.PathEscape(id)+"/secret", map[string]any{"name": name, "value": value}, nil)
}
