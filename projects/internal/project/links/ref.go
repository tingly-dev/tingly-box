package links

import (
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// One thread can hold issues and PRs of several repositories (a PR in the
// library its change needs, opened with gh). A bare "#13" then names no item:
// wherever the system writes a thread's link for a reader, it names the
// repository as soon as there is more than one.

// SeveralRepos says whether links are in more than one repository.
func SeveralRepos(links []db.ThreadLink) bool {
	for _, k := range links {
		if !SameRepo(k.Repo, links[0].Repo) {
			return true
		}
	}
	return false
}

// SameRepo compares two owner/name, as GitHub does: without case.
func SameRepo(a, b string) bool { return strings.EqualFold(a, b) }

// Ref names k among all (the thread's links): "#N" when they are all in one
// repository, "owner/name#N" otherwise.
func Ref(k db.ThreadLink, all []db.ThreadLink) string {
	if k.Repo != "" && SeveralRepos(all) {
		return k.Repo + "#" + strconv.Itoa(k.Number)
	}
	return "#" + strconv.Itoa(k.Number)
}

// WithNumber is the links with this number, in repo when repo is not empty.
func WithNumber(links []db.ThreadLink, repo string, number int) []db.ThreadLink {
	var out []db.ThreadLink
	for _, k := range links {
		if number > 0 && k.Number == number && (repo == "" || SameRepo(k.Repo, repo)) {
			out = append(out, k)
		}
	}
	return out
}

// Repos is the distinct repositories of links, in order.
func Repos(links []db.ThreadLink) []string {
	var out []string
	for _, k := range links {
		seen := false
		for _, r := range out {
			seen = seen || SameRepo(r, k.Repo)
		}
		if !seen {
			out = append(out, k.Repo)
		}
	}
	return out
}
