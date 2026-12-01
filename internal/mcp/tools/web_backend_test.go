package tools

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWebBackendDefaultsAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		tool      string
		env       map[string]string
		available bool
		want      string
		fail      bool
	}{
		{BuiltinWebSearchToolName, nil, false, "deepseek", false},
		{BuiltinWebFetchToolName, nil, false, "deepseek", false},
		{BuiltinWebSearchToolName, nil, true, "deepseek", false},
		{BuiltinWebFetchToolName, nil, true, "deepseek", false},
		{BuiltinWebSearchToolName, map[string]string{"SERPER_API_KEY": "key"}, false, "deepseek", false},
		{BuiltinWebFetchToolName, map[string]string{"SERPER_API_KEY": "key"}, false, "deepseek", false},
		{BuiltinWebSearchToolName, map[string]string{"SERPER_API_KEY": "key"}, true, "deepseek", false},
		{BuiltinWebFetchToolName, map[string]string{"SERPER_API_KEY": "key"}, true, "deepseek", false},
		{BuiltinWebSearchToolName, map[string]string{"WEB_SEARCH_BACKEND": "auto"}, true, "deepseek", false},
		{BuiltinWebFetchToolName, map[string]string{"WEB_FETCH_BACKEND": "auto"}, true, "deepseek", false},
		{BuiltinWebSearchToolName, map[string]string{"WEB_SEARCH_BACKEND": "auto"}, false, "deepseek", false},
		{BuiltinWebFetchToolName, map[string]string{"WEB_FETCH_BACKEND": "auto"}, false, "deepseek", false},
		{BuiltinWebSearchToolName, map[string]string{"SERPER_API_KEY": "key", "WEB_SEARCH_BACKEND": "deepseek"}, true, "deepseek", false},
		{BuiltinWebFetchToolName, map[string]string{"SERPER_API_KEY": "key", "WEB_FETCH_BACKEND": "deepseek"}, true, "deepseek", false},
		{BuiltinWebFetchToolName, map[string]string{"WEB_FETCH_BACKEND": "jina"}, true, "jina", false},
		{BuiltinWebSearchToolName, map[string]string{"WEB_SEARCH_BACKEND": "deepseek"}, false, "deepseek", true},
		{BuiltinWebFetchToolName, map[string]string{"WEB_FETCH_BACKEND": "serper"}, true, "", true},
	} {
		got, err := WebBackend(tc.env, tc.tool, tc.available)
		require.Equal(t, tc.want, got)
		if tc.fail {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
	}
}
