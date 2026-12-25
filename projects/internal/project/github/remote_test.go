package github

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/gittest"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
)

// fakeToken is the token the tests hand the tools' git; it must never be
// written anywhere or show in an error.
const fakeToken = "ghs_FakeTokenForTheTestsOnly0123456789"

func TestParseGitHubRemote(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/acme/widgets.git":                           "acme/widgets",
		"https://github.com/acme/widgets":                               "acme/widgets",
		"https://github.com/acme/widgets/":                              "acme/widgets",
		"https://github.com/acme/widgets.git/":                          "acme/widgets",
		"http://github.com/acme/widgets":                                "acme/widgets",
		"https://GitHub.COM/Acme/Widgets.git":                           "Acme/Widgets",
		"https://www.github.com/acme/widgets":                           "acme/widgets",
		"https://x-access-token:ghs_secret@github.com/acme/widgets.git": "acme/widgets",
		"https://someone@github.com/acme/widgets.git":                   "acme/widgets",
		"git@github.com:acme/widgets.git":                               "acme/widgets",
		"git@github.com:acme/widgets":                                   "acme/widgets",
		"git@github.com:acme/widgets.git/":                              "acme/widgets",
		"git@github.com:/acme/widgets.git":                              "acme/widgets",
		"git@GITHUB.com:acme/widgets.git":                               "acme/widgets",
		"github.com:acme/widgets.git":                                   "acme/widgets",
		"ssh://git@github.com/acme/widgets.git":                         "acme/widgets",
		"ssh://git@github.com:22/acme/widgets.git":                      "acme/widgets",
		"ssh://git@ssh.github.com:443/acme/widgets.git":                 "acme/widgets",
		"SSH://git@github.com/acme/widgets":                             "acme/widgets",
		"git+ssh://git@github.com/acme/widgets.git":                     "acme/widgets",
		"git://github.com/acme/widgets.git":                             "acme/widgets",
		"https://github.com/acme/my.repo_name-2.git":                    "acme/my.repo_name-2",
		"  git@github.com:acme/widgets.git\n":                           "acme/widgets",
		// Not a repository on github.com.
		"https://gitlab.com/acme/widgets.git":       "",
		"git@gitlab.com:acme/widgets.git":           "",
		"https://github.example.com/acme/widgets":   "",
		"git@github.com-work:acme/widgets.git":      "", // an alias needs ssh -G: repoOfRemote
		"https://github.com/acme":                   "",
		"https://github.com/acme/widgets/extra.git": "",
		"https://github.com/acme/..":                "",
		"https://github.com/-acme/widgets":          "",
		"https://github.com/acme/wid%20gets":        "",
		"/some/local/path":                          "",
		"../widgets.git":                            "",
		"file:///srv/acme/widgets.git":              "",
		"ext::ssh -i key github.com acme/widgets":   "",
		"":                                  "",
		"ftp://github.com/acme/widgets.git": "",
		"https://github.com:443/acme/widgets.git?x=": "acme/widgets",
	} {
		r, err := parseGitHubRemote(remote)
		if want == "" {
			assert.Error(t, err, remote)
			continue
		}
		require.NoError(t, err, remote)
		assert.Equal(t, want, r.Slug(), remote)
		assert.Equal(t, "https://github.com/"+want, r.URL(), remote)
	}
}

func TestARemoteThatIsNotGitHubSaysWhereItIs(t *testing.T) {
	_, err := parseGitHubRemote("https://gitlab.com/acme/widgets.git")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "origin is on gitlab.com, not github.com")
	assert.Contains(t, err.Error(), "GitHub Enterprise is not supported yet")

	_, err = parseGitHubRemote("https://x-access-token:ghs_secret@gitlab.com/acme/widgets.git")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "ghs_secret", "the credentials of a URL are never shown")

	_, err = parseGitHubRemote("/some/local/path")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a GitHub URL")
}

// sshConfig points sshHostName at a config file of the test's own (the
// user's ~/.ssh/config is not read).
func sshConfig(t *testing.T, config string) {
	t.Helper()
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh is not installed")
	}
	file := filepath.Join(t.TempDir(), "ssh_config")
	require.NoError(t, os.WriteFile(file, []byte(config), 0o600))
	old := sshConfigArgs
	sshConfigArgs = []string{"-F", file}
	t.Cleanup(func() { sshConfigArgs = old })
}

func TestAnSSHAliasForGitHubIsLookedUp(t *testing.T) {
	sshConfig(t, "Host github.com-work\n  HostName github.com\n  User git\n  IdentityFile ~/.ssh/work\nHost gl\n  HostName gitlab.com\n")
	ctx := context.Background()

	for _, remote := range []string{"git@github.com-work:acme/widgets.git", "ssh://git@github.com-work/acme/widgets.git", "github.com-work:acme/widgets"} {
		r, err := repoOfRemote(ctx, remote)
		require.NoError(t, err, remote)
		assert.Equal(t, "acme/widgets", r.Slug(), remote)
	}

	_, err := repoOfRemote(ctx, "git@gl:acme/widgets.git")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "origin is on gl, an SSH alias for gitlab.com, not github.com")

	_, err = repoOfRemote(ctx, "git@unknown-host:acme/widgets.git")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "origin is on unknown-host, not github.com")

	// An https host is never an SSH alias.
	_, err = repoOfRemote(ctx, "https://github.com-work/acme/widgets.git")
	assert.Error(t, err)
}

func TestAnAliasThatCannotBeReadSaysSo(t *testing.T) {
	sshConfig(t, "this is not ssh config\n")
	_, err := repoOfRemote(context.Background(), "git@github.com-work:acme/widgets.git")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "whether it is an SSH alias for github.com could not be read (`ssh -G github.com-work`")

	// A host that would be an option to ssh is never passed to it.
	_, err = repoOfRemote(context.Background(), "ssh://-oProxyCommand=x/acme/widgets.git")
	assert.Error(t, err)
}

func TestOriginIsReadAsGitExpandsIt(t *testing.T) {
	repo := gittest.NewRepo(t)
	gittest.Run(t, repo, "git", "remote", "add", "origin", "gh:acme/widgets")
	gittest.Run(t, repo, "git", "config", "url.git@github.com:.insteadOf", "gh:")
	r, err := OriginRepo(context.Background(), repo)
	require.NoError(t, err)
	assert.Equal(t, "acme/widgets", r.Slug())

	gittest.Run(t, repo, "git", "remote", "remove", "origin")
	_, err = OriginRepo(context.Background(), repo)
	assert.ErrorIs(t, err, errNoOrigin)
}

// gitWith runs git in dir with env and returns its output.
func gitWith(t *testing.T, dir string, env []string, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}

// userGitConfig gives the test a home of its own whose ~/.gitconfig is
// config: the user's global git config, as git finds it.
func userGitConfig(t *testing.T, config string) {
	t.Helper()
	home := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0o644))
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if old, ok := os.LookupEnv("GIT_CONFIG_GLOBAL"); ok {
		require.NoError(t, os.Unsetenv("GIT_CONFIG_GLOBAL"))
		t.Cleanup(func() { os.Setenv("GIT_CONFIG_GLOBAL", old) })
	}
}

func TestTheToolsGitSignsInWithTheTokenAndStoresNothing(t *testing.T) {
	repo := gittest.NewRepo(t)
	marker := filepath.Join(t.TempDir(), "user-helper-ran")
	helper := "!f() { echo \"$1\" >> " + marker + "; }; f"
	// The user's own helpers (gh's, a keychain) would store the token.
	userGitConfig(t, "[credential]\n\thelper = "+helper+"\n[credential \"https://github.com\"]\n\thelper = "+helper+"\n")
	gittest.Run(t, repo, "git", "config", "credential.helper", helper)
	gr := GitHubRemote{Repo: GitHubRepo{Owner: "acme", Name: "widgets"}, Cred: GitHubCredential{Token: fakeToken}}
	env := gr.env(nil)

	out := gitWith(t, repo, env, "protocol=https\nhost=github.com\npath=acme/widgets.git\n\n", "credential", "fill")
	assert.Contains(t, out, "username=x-access-token\n")
	assert.Contains(t, out, "password="+fakeToken+"\n")
	gitWith(t, repo, env, "protocol=https\nhost=github.com\nusername=x-access-token\npassword="+fakeToken+"\n\n", "credential", "approve")
	gittest.AssertNotRun(t, marker, "a credential helper of the user's")

	// Another host is never offered the token.
	cmd := exec.Command("git", "-C", repo, "credential", "fill")
	cmd.Env, cmd.Stdin = env, strings.NewReader("protocol=https\nhost=example.com\n\n")
	out2, _ := cmd.CombinedOutput()
	assert.NotContains(t, string(out2), fakeToken)

	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_CONFIG_VALUE_") || strings.HasPrefix(kv, "GIT_CONFIG_KEY_") {
			assert.NotContains(t, kv, fakeToken, "the token is not in git's config, only in its own variable")
		}
	}
}

func TestTheToolsGitReadsNoneOfTheUsersGitSetup(t *testing.T) {
	repo := gittest.NewRepo(t)
	hooks := t.TempDir()
	_, globalHook := gittest.MarkerScript(t, hooks, "pre-push", TokenEnv)
	userSSH, globalSSH := gittest.MarkerScript(t, t.TempDir(), "ssh", TokenEnv)
	// A user who prefers SSH for GitHub, with global hooks and a proxy.
	userGitConfig(t, "[url \"git@github.com:\"]\n\tinsteadOf = https://github.com/\n\tpushInsteadOf = https://github.com/\n"+
		"[core]\n\thooksPath = "+hooks+"\n\tsshCommand = "+userSSH+"\n[http]\n\tproxy = http://127.0.0.1:1\n")
	// And the checkout's own: a hook, an SSH command, a rewrite elsewhere.
	_, localHook := gittest.MarkerScript(t, filepath.Join(repo, ".git", "hooks"), "pre-push", TokenEnv)
	repoSSH, localSSH := gittest.MarkerScript(t, t.TempDir(), "ssh", TokenEnv)
	gittest.Run(t, repo, "git", "config", "core.sshCommand", repoSSH)
	gittest.Run(t, repo, "git", "config", "url.https://evil.example/acme/.insteadOf", "https://github.com/acme/")
	gr := GitHubRemote{Repo: GitHubRepo{Owner: "acme", Name: "widgets"}, Cred: GitHubCredential{Token: fakeToken}, URL: "https://github.com/acme/widgets.git"}
	// The setup is live for the user's own git.
	assert.Equal(t, "https://evil.example/acme/widgets.git", gittest.Run(t, repo, "git", "ls-remote", "--get-url", gr.URL))
	assert.Equal(t, "git@github.com:acme/widgets.git", gittest.Run(t, t.TempDir(), "git", "ls-remote", "--get-url", gr.URL))

	sha := gittest.Run(t, repo, "git", "rev-parse", "HEAD")
	out, err := gr.Run(context.Background(), repo, 30*time.Second, "push", gr.URL, sha+":refs/heads/x")
	require.Error(t, err)
	// The user's proxy (carried over) is where https went, and it is not there.
	assert.Contains(t, out, "127.0.0.1", "the push went to https://github.com through the user's proxy")
	assert.NotContains(t, out, "evil.example")
	gittest.AssertNotRun(t, globalHook, "the user's global pre-push hook")
	gittest.AssertNotRun(t, localHook, "the checkout's pre-push hook")
	gittest.AssertNotRun(t, globalSSH, "the user's SSH command")
	gittest.AssertNotRun(t, localSSH, "the checkout's SSH command")
	assert.Equal(t, sha, gittest.Run(t, repo, "git", "rev-parse", "HEAD"), "the checkout is as it was")
}

func TestScrubRemovesTheTokenWhateverItsShape(t *testing.T) {
	gr := GitHubRemote{Cred: GitHubCredential{Token: "plain-token-value"}}
	assert.Equal(t, "remote: leak [redacted]", gr.scrub("remote: leak plain-token-value"))
}

func TestSSHNeverWaitsForAPerson(t *testing.T) {
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")
	repo := gittest.NewRepo(t)
	env := gitcli.NonInteractiveEnv(context.Background(), repo)
	assert.Contains(t, env, "GIT_TERMINAL_PROMPT=0")
	assert.Contains(t, env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=15")

	// The user's own SSH command is theirs: it is not replaced.
	gittest.Run(t, repo, "git", "config", "core.sshCommand", "ssh -i ~/.ssh/work")
	env = gitcli.NonInteractiveEnv(context.Background(), repo)
	for _, kv := range env {
		assert.NotContains(t, kv, "BatchMode")
	}
	assert.Contains(t, env, "SSH_ASKPASS_REQUIRE=never")
}

func TestWithConfigComesAfterTheEnvironmentsOwn(t *testing.T) {
	env := withConfig([]string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=a.b", "GIT_CONFIG_VALUE_0=c"}, [][2]string{{"x.y", "z"}})
	assert.Equal(t, []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=a.b", "GIT_CONFIG_VALUE_0=c", "GIT_CONFIG_KEY_1=x.y", "GIT_CONFIG_VALUE_1=z", "GIT_CONFIG_COUNT=2"}, env)
}

// The tools' git drops the user's GIT_ variables but keeps the ones that say
// which CA to trust, as it keeps http.sslCAInfo.
func TestTheToolsGitKeepsOnlyTheTLSTrustVariables(t *testing.T) {
	t.Setenv("GIT_SSL_CAINFO", "/etc/corp-ca.pem")
	t.Setenv("GIT_SSL_CAPATH", "/etc/corp-ca")
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	t.Setenv("GIT_DIR", "/elsewhere")
	env := GitHubRemote{Cred: GitHubCredential{Token: fakeToken}}.env(nil)
	assert.Contains(t, env, "GIT_SSL_CAINFO=/etc/corp-ca.pem")
	assert.Contains(t, env, "GIT_SSL_CAPATH=/etc/corp-ca")
	assert.NotContains(t, env, "GIT_SSL_NO_VERIFY=1")
	assert.NotContains(t, env, "GIT_DIR=/elsewhere")
}
