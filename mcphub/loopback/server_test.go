package loopback

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func status(t *testing.T, url string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = res.Body.Close()
	return res.StatusCode
}

func build() (*mcp.Server, any, error) {
	return mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil), "state", nil
}

func TestAddRevokeAndClose(t *testing.T) {
	s := New("tingly-test", "loopback-test")
	t.Cleanup(func() { _ = s.Close(context.Background()) })

	cfg, state, err := s.Add("a", build)
	require.NoError(t, err)
	assert.Equal(t, "state", state)
	again, _, err := s.Add("a", func() (*mcp.Server, any, error) { t.Fatal("rebuilt"); return nil, nil, nil })
	require.NoError(t, err)
	assert.Equal(t, cfg, again, "a key keeps its config")

	var conf struct {
		McpServers map[string]struct{ Type, URL string }
	}
	b, err := os.ReadFile(cfg)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(b, &conf))
	assert.Equal(t, "http", conf.McpServers["tingly-test"].Type)
	url := conf.McpServers["tingly-test"].URL
	assert.Equal(t, url, s.URL("a"))
	assert.NotEqual(t, http.StatusNotFound, status(t, url))

	cfgB, _, err := s.Add("b", build)
	require.NoError(t, err)

	s.Revoke("a")
	_, err = os.Stat(cfg)
	assert.True(t, os.IsNotExist(err))
	assert.Equal(t, http.StatusNotFound, status(t, url))
	assert.Equal(t, "", s.URL("a"))
	assert.NotEqual(t, http.StatusNotFound, status(t, s.URL("b")))
	s.Revoke("nope")

	require.NoError(t, s.Close(context.Background()))
	_, err = os.Stat(cfgB)
	assert.True(t, os.IsNotExist(err), "Close removes every config")
}
