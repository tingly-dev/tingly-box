package advisortools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeBackend struct {
	models []Model
	status int
	body   string
	got    map[string]any
}

func (f *fakeBackend) Models() []Model { return f.models }

func (f *fakeBackend) Chat(_ context.Context, body []byte) (int, []byte, error) {
	_ = json.Unmarshal(body, &f.got)
	return f.status, []byte(f.body), nil
}

func call(t *testing.T, b *fakeBackend, args string) (string, bool) {
	t.Helper()
	result, err := New(b).CallTool(context.Background(), "advisor", args)
	require.NoError(t, err)
	return result.FirstText(), result.IsError
}

func TestAdvisorSendsQuestionAndContext(t *testing.T) {
	b := &fakeBackend{models: []Model{{Name: "*"}, {Name: "reviewer"}}, status: http.StatusOK,
		body: `{"choices":[{"message":{"role":"assistant","content":"Ship it, but add a test."}}]}`}
	text, isErr := call(t, b, `{"question":"Is this done?","context":"I fixed the bug."}`)
	require.False(t, isErr)
	require.Equal(t, "Ship it, but add a test.", text)
	require.Equal(t, "reviewer", b.got["model"], "the first non-wildcard model is the default")
	messages := b.got["messages"].([]any)
	require.Len(t, messages, 2)
	require.Contains(t, messages[1].(map[string]any)["content"], "I fixed the bug.")
	require.Contains(t, messages[1].(map[string]any)["content"], "Is this done?")
}

func TestAdvisorValidatesBeforeSpending(t *testing.T) {
	b := &fakeBackend{models: []Model{{Name: "reviewer"}}}
	text, isErr := call(t, b, `{}`)
	require.True(t, isErr)
	require.Contains(t, text, "question is required")
	require.Nil(t, b.got, "no upstream request without a question")

	text, isErr = call(t, b, `{"question":"q","model":"nope"}`)
	require.True(t, isErr)
	require.Contains(t, text, `unknown model "nope"`)
	require.Contains(t, text, "- reviewer")

	text, isErr = call(t, &fakeBackend{}, `{"question":"q"}`)
	require.True(t, isErr)
	require.Contains(t, text, "no chat model is set up")
}

func TestAdvisorReportsUpstreamFailure(t *testing.T) {
	b := &fakeBackend{models: []Model{{Name: "*"}}, status: http.StatusBadGateway, body: `{"error":{"message":"upstream down"}}`}
	text, isErr := call(t, b, `{"question":"q","model":"openai/gpt-5"}`)
	require.True(t, isErr)
	require.Equal(t, "openai/gpt-5", b.got["model"], "the wildcard rule accepts any name, as the gateway does")
	require.Contains(t, text, "upstream down")
}
