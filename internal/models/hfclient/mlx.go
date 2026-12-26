package hfclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/mlxmodel"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ErrNotMLX is a repository without a model in Apple's MLX format.
var ErrNotMLX = errors.New("this repository has no model in the MLX format")

// MLXRepo is a model in Apple's MLX format in a repository of its own
// (#1709): a folder's worth of files, where a GGUF model is one.
type MLXRepo struct {
	// Name is the repository's, without its owner.
	Name string
	// Details is what config.json says.
	Details mlxmodel.Details
	// Files are the ones running the model takes, all at one revision.
	Files []File
}

// notOwners are huggingface.co's own pages, which look like an owner.
var notOwners = []string{"api", "blog", "collections", "datasets", "docs", "join", "models", "organizations", "papers", "posts", "settings", "spaces", "tasks"}

// ParseRepoURL splits a model repository's page, https://huggingface.co/{repo}
// or https://huggingface.co/{repo}/tree/{rev}. ok is false for any other
// address, a file's included.
func ParseRepoURL(raw string) (repo, rev string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || (u.Host != "huggingface.co" && u.Host != "www.huggingface.co") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || slices.Contains(parts, "") || slices.Contains(parts, "..") || slices.Contains(notOwners, parts[0]) {
		return "", "", false
	}
	switch {
	case len(parts) == 2:
		return parts[0] + "/" + parts[1], "main", true
	case len(parts) == 4 && parts[2] == "tree":
		return parts[0] + "/" + parts[1], parts[3], true
	}
	return "", "", false
}

// RepoURL is a model repository's page.
func RepoURL(repo string) string { return "https://huggingface.co/" + repo }

// MLX reads the MLX model behind a repository's page, without downloading
// its weights. A repository with something else is ErrNotMLX.
func (c *Client) MLX(ctx context.Context, repoURL string) (MLXRepo, error) {
	repo, rev, ok := ParseRepoURL(repoURL)
	if !ok {
		return MLXRepo{}, fmt.Errorf("not a Hugging Face repository")
	}
	var info struct {
		SHA     string   `json:"sha"`
		Tags    []string `json:"tags"`
		Library string   `json:"library_name"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("%s/models/%s/revision/%s", c.BaseURL, repo, url.PathEscape(rev)), &info); err != nil {
		return MLXRepo{}, err
	}
	// The files come from the revision main is at now, so one changed while
	// the model downloads doesn't mix two versions of it.
	if info.SHA != "" {
		rev = info.SHA
	}
	files, err := c.tree(ctx, repo, rev)
	if err != nil {
		return MLXRepo{}, err
	}
	out := MLXRepo{Name: path.Base(repo)}
	config, weights := false, false
	for _, f := range files {
		if !mlxmodel.Needed(f.Path) {
			continue
		}
		out.Files = append(out.Files, f)
		config = config || f.Path == "config.json"
		weights = weights || strings.HasSuffix(f.Path, ".safetensors")
	}
	if !config || !weights {
		return MLXRepo{}, ErrNotMLX
	}
	resp, err := c.get(ctx, fmt.Sprintf("%s/%s/resolve/%s/config.json", strings.TrimSuffix(c.BaseURL, "/api"), repo, url.PathEscape(rev)))
	if err != nil {
		return MLXRepo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return MLXRepo{}, fmt.Errorf("huggingface status %d for config.json", resp.StatusCode)
	}
	d, quantized, err := mlxmodel.ReadConfig(resp.Body)
	if err != nil {
		return MLXRepo{}, err
	}
	if d.Architecture == "" || (!quantized && info.Library != "mlx" && !slices.Contains(info.Tags, "mlx")) {
		return MLXRepo{}, ErrNotMLX
	}
	d.Name = out.Name
	out.Details = d
	return out, nil
}

func (c *Client) getJSON(ctx context.Context, u string, into any) error {
	resp, err := c.get(ctx, u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("huggingface api status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// mapMLX is a search result for an MLX repository, or one without an
// address for a model Toskar can't run, such as a speech model.
func mapMLX(m hfModel) contracts.BrowseModel {
	repo := m.ID
	if repo == "" {
		repo = m.ModelID
	}
	if repo == "" || (m.Config.ModelType != "" && !mlxmodel.Supported(m.Config.ModelType)) ||
		!slices.Contains([]string{"", "text-generation", "image-text-to-text"}, m.PipelineTag) {
		return contracts.BrowseModel{}
	}
	// Toskar doesn't show pictures to MLX models yet, so none is a vision
	// model here.
	tags := slices.DeleteFunc(searchTags(repo, m.Tags, false), func(t string) bool { return t == "vision" })
	if len(tags) == 0 {
		tags = []string{"general"}
	}
	return contracts.BrowseModel{
		ID:          sanitizeID(repo),
		DisplayName: friendlyName(repo, repo),
		Summary:     "From Hugging Face · " + repo,
		RepoID:      repo,
		Filename:    path.Base(repo),
		SourceURL:   RepoURL(repo),
		Format:      "mlx",
		Parameters:  mlxmodel.SizeLabel(path.Base(repo)),
		Variant:     "MLX",
		Downloads:   m.Downloads,
		Tags:        tags,
	}
}
