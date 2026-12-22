package protocoltest

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	builtinserver "github.com/tingly-dev/tingly-box/internal/mcp/builtin_server"
)

// webtoolsFixtureEnv carries the loopback fixture URL into the re-executed
// builtin stdio server (the registered builtin source forwards its source Env
// to the child process).
const webtoolsFixtureEnv = "TINGLY_WEBTOOLS_E2E_FIXTURE"

// MaybeRunWebtoolsFixture makes a process re-exec'd as the builtin web-tool
// stdio server run for real, replacing only its outbound HTTP boundary with the
// loopback fixture addressed by webtoolsFixtureEnv. The registered builtin
// source launches os.Executable() with the single argument "mcp-builtin", so
// both the go test binary (TestMain) and the harness binary (main) call this at
// startup. No endpoint override exists in production; only the subprocess's
// DefaultTransport is swapped, so Serper/Jina/DeepSeek request building and
// result formatting all run through the real code.
//
// Returns immediately (does not exit) for any other invocation; exits the
// process once it has served as the builtin stdio server.
func MaybeRunWebtoolsFixture() {
	if len(os.Args) != 2 || os.Args[1] != "mcp-builtin" {
		return
	}
	fixture, err := url.Parse(os.Getenv(webtoolsFixtureEnv))
	if err != nil || fixture.Scheme != "http" || !strings.HasPrefix(fixture.Host, "127.0.0.1:") {
		fmt.Fprintln(os.Stderr, "builtin test subprocess requires a loopback fixture")
		os.Exit(2)
	}
	http.DefaultTransport = &webtoolsFixtureTransport{fixture: fixture, transport: &http.Transport{}}
	if err := builtinserver.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// webtoolsFixtureHosts are the public web-tool backends the fixture stands in
// for; a request to one is served at <fixture>/<host><path>.
var webtoolsFixtureHosts = map[string]bool{
	"google.serper.dev": true, // Serper search
	"r.jina.ai":         true, // Jina fetch
	"api.deepseek.com":  true, // DeepSeek search + fetch (the default backend; duo Web Tool routes)
}

type webtoolsFixtureTransport struct {
	fixture   *url.URL
	transport *http.Transport
}

func (t *webtoolsFixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != "https" || !webtoolsFixtureHosts[request.URL.Host] {
		return nil, fmt.Errorf("webtools E2E blocked non-fixture destination %s", request.URL)
	}
	clone := request.Clone(request.Context())
	endpoint := *request.URL
	endpoint.Path = "/" + request.URL.Host + endpoint.Path
	endpoint.Scheme, endpoint.Host = t.fixture.Scheme, t.fixture.Host
	clone.URL, clone.Host = &endpoint, t.fixture.Host
	return t.transport.RoundTrip(clone)
}
