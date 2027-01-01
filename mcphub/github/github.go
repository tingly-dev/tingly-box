// Package github is the built-in GitHub MCP toolset: the official
// github-mcp-server's tool names over the host's own gh, so a host that
// filters by that subset (Tingly Box's GitHub preset) can run this server in
// its place, with no token to configure. Tools take owner/repo arguments, which
// is what host-side repository scopes read.
//
// It is deliberately small and knows nothing about a host's data: no threads,
// no links, no credentials beyond what `gh` holds. Projects' own GitHub tools
// (which record links and gate merges) stay in Projects and share only the gh
// runner with this package.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tingly-dev/tingly-box/mcphub/gh"
	"github.com/tingly-dev/tingly-box/mcphub/tool"
)

// RemoteEndpoint is the hosted github-mcp-server, for a host that connects to
// it with a token instead of running this toolset.
const RemoteEndpoint = "https://api.githubcopilot.com/mcp/"

// Client is GitHub as the signed-in user, over gh.
type Client struct {
	Runner gh.Runner
}

// Repo is owner/name.
type Repo struct{ Owner, Name string }

var (
	ownerShape = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)
	nameShape  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// repo validates what becomes part of an API path.
func repo(owner, name string) (Repo, error) {
	if !ownerShape.MatchString(owner) || !nameShape.MatchString(name) || name == "." || name == ".." {
		return Repo{}, fmt.Errorf("invalid repository %q/%q: owner and repo must be GitHub names", owner, name)
	}
	return Repo{owner, name}, nil
}

func (r Repo) path() string { return "repos/" + r.Owner + "/" + r.Name }

// Item is an issue or a pull request as the tools answer it.
type Item struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	State     string `json:"state"`
	URL       string `json:"url"`
	Body      string `json:"body,omitempty"`
	Author    string `json:"author,omitempty"`
	Draft     bool   `json:"draft,omitempty"`
	Merged    bool   `json:"merged,omitempty"`
	Mergeable *bool  `json:"mergeable,omitempty"`
	Head      string `json:"head,omitempty"`
	Base      string `json:"base,omitempty"`
	IsPR      bool   `json:"is_pull_request,omitempty"`
}

type apiItem struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	State     string `json:"state"`
	HTMLURL   string `json:"html_url"`
	Body      string `json:"body"`
	Draft     bool   `json:"draft"`
	Merged    bool   `json:"merged"`
	Mergeable *bool  `json:"mergeable"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
	Head struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	PullRequest *json.RawMessage `json:"pull_request"`
}

func (a apiItem) item(pr bool) Item {
	return Item{Number: a.Number, Title: a.Title, State: a.State, URL: a.HTMLURL, Body: a.Body,
		Author: a.User.Login, Draft: a.Draft, Merged: a.Merged, Mergeable: a.Mergeable,
		Head: a.Head.Ref, Base: a.Base.Ref, IsPR: pr || a.PullRequest != nil}
}

func (c Client) api(ctx context.Context, method, path string, body, out any) error {
	return c.Runner.API(ctx, method, path, body, out)
}

func (c Client) me(ctx context.Context) (string, error) {
	var out struct {
		Login string `json:"login"`
	}
	err := c.api(ctx, "GET", "user", nil, &out)
	return out.Login, err
}

func (c Client) list(ctx context.Context, r Repo, kind, state string) ([]Item, error) {
	q := url.Values{"state": {state}, "per_page": {"50"}}
	var raw []apiItem
	if err := c.api(ctx, "GET", r.path()+"/"+kind+"?"+q.Encode(), nil, &raw); err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(raw))
	for _, a := range raw {
		// The issues endpoint lists pull requests too.
		if kind == "issues" && a.PullRequest != nil {
			continue
		}
		items = append(items, a.item(kind == "pulls"))
	}
	return items, nil
}

func (c Client) read(ctx context.Context, r Repo, kind string, number int) (Item, error) {
	var a apiItem
	if err := c.api(ctx, "GET", fmt.Sprintf("%s/%s/%d", r.path(), kind, number), nil, &a); err != nil {
		return Item{}, err
	}
	return a.item(kind == "pulls"), nil
}

func (c Client) defaultBranch(ctx context.Context, r Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.api(ctx, "GET", r.path(), nil, &out); err != nil {
		return "", err
	}
	if out.DefaultBranch == "" {
		return "", errors.New("GitHub did not name the repository's default branch; pass base")
	}
	return out.DefaultBranch, nil
}

func (c Client) write(ctx context.Context, method, path string, fields map[string]any, pr bool) (Item, error) {
	var a apiItem
	if err := c.api(ctx, method, path, fields, &a); err != nil {
		return Item{}, err
	}
	return a.item(pr), nil
}

// set puts the non-empty fields of in into an edit body: only what the caller
// gave changes.
func set(fields map[string]any, kv ...string) map[string]any {
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			fields[kv[i]] = kv[i+1]
		}
	}
	return fields
}

func jsonOut(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func merge(maps ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// Tools is every tool the built-in server offers, over c. Errors the tools
// answer go through gh.Redact.
func Tools(c Client) []tool.Definition {
	repoProps := map[string]any{
		"owner": tool.StrProp("Repository owner (the GitHub account or organization name)"),
		"repo":  tool.StrProp("Repository name"),
	}
	number := func(desc string) map[string]any { return map[string]any{"type": "integer", "minimum": 1, "description": desc} }
	state := map[string]any{"type": "string", "description": "Filter by state: open, closed or all", "default": "open",
		"enum": []string{"open", "closed", "all"}}

	type repoArgs struct{ Owner, Repo string }
	type numbered struct {
		Owner, Repo string
		IssueNumber int `json:"issue_number"`
		PullNumber  int `json:"pull_number"`
	}
	typed := func(fn func(ctx context.Context, in numbered) (string, error)) tool.Handler {
		return redacted(tool.Typed(fn))
	}

	return []tool.Definition{
		{
			Name: "get_me", Description: "Get the signed-in GitHub user", Strict: true, ReadOnly: true,
			Handle: redacted(tool.Typed(func(ctx context.Context, _ struct{}) (string, error) {
				login, err := c.me(ctx)
				if err != nil {
					return "", err
				}
				return jsonOut(map[string]string{"login": login})
			})),
		},
		{
			Name: "list_issues", Description: "List a repository's issues (pull requests are not included)", ReadOnly: true,
			Properties: merge(repoProps, map[string]any{"state": state}), Required: []string{"owner", "repo"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct{ Owner, Repo, State string }) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				items, err := c.list(ctx, r, "issues", orOpen(in.State))
				if err != nil {
					return "", err
				}
				return jsonOut(items)
			})),
		},
		{
			Name: "issue_read", Description: "Get an issue (or a pull request, as GitHub lists it among issues): title, body and state", ReadOnly: true,
			Properties: merge(repoProps, map[string]any{"issue_number": number("Issue number")}), Required: []string{"owner", "repo", "issue_number"},
			Handle: typed(func(ctx context.Context, in numbered) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				item, err := c.read(ctx, r, "issues", in.IssueNumber)
				if err != nil {
					return "", err
				}
				return jsonOut(item)
			}),
		},
		{
			Name: "issue_write", Description: "Create an issue, or update one when issue_number is given (only the fields that are set change; state may be open or closed)",
			Properties: merge(repoProps, map[string]any{
				"issue_number": number("Issue number, to update"),
				"title":        tool.StrProp("Issue title (required to create)"),
				"body":         tool.StrProp("Issue body (markdown)"),
				"state":        map[string]any{"type": "string", "description": "New state, to update: open or closed", "enum": []string{"open", "closed"}},
			}),
			Required: []string{"owner", "repo"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct {
				Owner, Repo, Title, Body, State string
				IssueNumber                     int `json:"issue_number"`
			}) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				if in.IssueNumber == 0 {
					if in.Title == "" {
						return "", errors.New("title is required to create an issue")
					}
					item, err := c.write(ctx, "POST", r.path()+"/issues", set(map[string]any{}, "title", in.Title, "body", in.Body), false)
					if err != nil {
						return "", err
					}
					return jsonOut(item)
				}
				item, err := c.write(ctx, "PATCH", fmt.Sprintf("%s/issues/%d", r.path(), in.IssueNumber),
					set(map[string]any{}, "title", in.Title, "body", in.Body, "state", in.State), false)
				if err != nil {
					return "", err
				}
				return jsonOut(item)
			})),
		},
		{
			Name: "add_issue_comment", Description: "Add a comment to an issue or pull request",
			Properties: merge(repoProps, map[string]any{"issue_number": number("Issue or pull request number"), "body": tool.StrProp("Comment text (markdown)")}),
			Required:   []string{"owner", "repo", "issue_number", "body"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct {
				Owner, Repo, Body string
				IssueNumber       int `json:"issue_number"`
			}) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				var out struct {
					HTMLURL string `json:"html_url"`
				}
				if err := c.api(ctx, "POST", fmt.Sprintf("%s/issues/%d/comments", r.path(), in.IssueNumber), map[string]any{"body": in.Body}, &out); err != nil {
					return "", err
				}
				return jsonOut(map[string]string{"url": out.HTMLURL})
			})),
		},
		{
			Name: "list_pull_requests", Description: "List a repository's pull requests", ReadOnly: true,
			Properties: merge(repoProps, map[string]any{"state": state}), Required: []string{"owner", "repo"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct{ Owner, Repo, State string }) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				items, err := c.list(ctx, r, "pulls", orOpen(in.State))
				if err != nil {
					return "", err
				}
				return jsonOut(items)
			})),
		},
		{
			Name: "pull_request_read", Description: "Get a pull request: title, body, state, branches and mergeability", ReadOnly: true,
			Properties: merge(repoProps, map[string]any{"pull_number": number("Pull request number")}), Required: []string{"owner", "repo", "pull_number"},
			Handle: typed(func(ctx context.Context, in numbered) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				item, err := c.read(ctx, r, "pulls", in.PullNumber)
				if err != nil {
					return "", err
				}
				return jsonOut(item)
			}),
		},
		{
			Name: "create_pull_request", Description: "Open a pull request from one of this repository's branches",
			Properties: merge(repoProps, map[string]any{
				"title": tool.StrProp("Pull request title"),
				"body":  tool.StrProp("Pull request body (markdown)"),
				"head":  tool.StrProp("Branch with the changes"),
				"base":  tool.StrProp("Branch to merge into (the repository's default branch when empty)"),
				"draft": map[string]any{"type": "boolean", "description": "Open as a draft"},
			}),
			Required: []string{"owner", "repo", "title", "head"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct {
				Owner, Repo, Title, Body, Head, Base string
				Draft                                bool
			}) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				// GitHub requires a base: an empty one is the default branch.
				base := in.Base
				if base == "" {
					if base, err = c.defaultBranch(ctx, r); err != nil {
						return "", err
					}
				}
				item, err := c.write(ctx, "POST", r.path()+"/pulls",
					map[string]any{"title": in.Title, "body": in.Body, "head": in.Head, "base": base, "draft": in.Draft}, true)
				if err != nil {
					return "", err
				}
				return jsonOut(item)
			})),
		},
		{
			Name: "update_pull_request", Description: "Change a pull request's title, body or base branch (only the fields that are set change)",
			Properties: merge(repoProps, map[string]any{
				"pull_number": number("Pull request number"),
				"title":       tool.StrProp("New title"),
				"body":        tool.StrProp("New body (markdown)"),
				"base":        tool.StrProp("New base branch"),
			}),
			Required: []string{"owner", "repo", "pull_number"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct {
				Owner, Repo, Title, Body, Base string
				PullNumber                     int `json:"pull_number"`
			}) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				item, err := c.write(ctx, "PATCH", fmt.Sprintf("%s/pulls/%d", r.path(), in.PullNumber),
					set(map[string]any{}, "title", in.Title, "body", in.Body, "base", in.Base), true)
				if err != nil {
					return "", err
				}
				return jsonOut(item)
			})),
		},
		{
			Name: "list_branches", Description: "List a repository's branches", ReadOnly: true,
			Properties: repoProps, Required: []string{"owner", "repo"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in repoArgs) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				var raw []struct {
					Name string `json:"name"`
				}
				if err := c.api(ctx, "GET", r.path()+"/branches?per_page=100", nil, &raw); err != nil {
					return "", err
				}
				names := make([]string, 0, len(raw))
				for _, b := range raw {
					names = append(names, b.Name)
				}
				return jsonOut(names)
			})),
		},
		{
			Name: "get_file_contents", Description: "Get one file of a repository (content is base64, as GitHub answers it)", ReadOnly: true,
			Properties: merge(repoProps, map[string]any{
				"path": tool.StrProp("Path to the file in the repository"),
				"ref":  tool.StrProp("Branch or tag or commit to read (the default branch when empty)"),
			}),
			Required: []string{"owner", "repo", "path"},
			Handle: redacted(tool.Typed(func(ctx context.Context, in struct{ Owner, Repo, Path, Ref string }) (string, error) {
				r, err := repo(in.Owner, in.Repo)
				if err != nil {
					return "", err
				}
				p, err := gh.EscapePath(in.Path)
				if err != nil {
					return "", err
				}
				path := r.path() + "/contents/" + p
				if in.Ref != "" {
					path += "?" + url.Values{"ref": {in.Ref}}.Encode()
				}
				var out json.RawMessage
				if err := c.api(ctx, "GET", path, nil, &out); err != nil {
					return "", err
				}
				return string(out), nil
			})),
		},
	}
}

func orOpen(s string) string {
	if s == "" {
		return "open"
	}
	return s
}

// redacted keeps a credential out of whatever a handler answers.
func redacted(h tool.Handler) tool.Handler {
	return func(ctx context.Context, call tool.Call) (*mcp.CallToolResult, error) {
		res, err := h(ctx, call)
		if err != nil {
			return nil, errors.New(gh.Redact(err.Error()))
		}
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				t.Text = gh.Redact(t.Text)
			}
		}
		return res, nil
	}
}

func register(srv *mcp.Server, c Client) error {
	for _, d := range Tools(c) {
		if _, err := tool.Register(srv, d); err != nil {
			return err
		}
	}
	return nil
}

// Serve runs the built-in GitHub MCP server over stdio, as the host binary's
// `mcp-github` subcommand. It ends when stdin closes.
func Serve(ctx context.Context) error {
	srv := mcp.NewServer(&mcp.Implementation{Name: "tingly-github", Version: "1.0.0"}, nil)
	if err := register(srv, Client{}); err != nil {
		return err
	}
	return srv.Run(ctx, &mcp.StdioTransport{})
}
