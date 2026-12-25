package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestCodexPolicyRejection(t *testing.T) {
	const created = "data: " + `{"type":"response.created","sequence_number":0,"response":{"id":"resp_x","created_at":123,"status":"in_progress"}}` + "\n\n"
	const nested = `{"type":"error","error":{"code":"cyber_policy","message":"blocked","param":"private"}}`
	const flat = `{"type":"error","code":"bio_policy","message":"blocked","param":"private"}`
	params := responses.ResponseNewParams{Model: "gpt-5"}
	for _, tc := range []struct{ name, prefix, event, code string }{
		{"first", "", nested, "cyber_policy"},
		{"nested", created, nested, "cyber_policy"},
		{"flat", created, flat, "bio_policy"},
		{"transient", created, strings.Replace(nested, "cyber_policy", "server_error", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := rtPtr(func(r *http.Request) (*http.Response, error) {
				body := tc.prefix + "data: " + tc.event + "\n\n" + created
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})
			c := &CodexClient{OpenAIClient: &OpenAIClient{client: openai.NewClient(option.WithBaseURL("https://codex.test/v1"), option.WithAPIKey("test"), option.WithHTTPClient(&http.Client{Transport: transport}))}}
			if tc.name == "first" {
				for _, ua := range []string{"codex_exec/0.159.0", "codex_cli_rs/0.159.0"} {
					ctx := typ.WithClientUserAgent(context.Background(), ua)
					cli := c.ResponsesNewStreaming(ctx, params)
					require.True(t, cli.Next())
					event := cli.Current()
					require.Equal(t, "response.failed", event.Type)
					require.Zero(t, event.SequenceNumber)
					require.True(t, strings.HasPrefix(event.Response.ID, "resp_"))
					require.Equal(t, "blocked", event.Response.Error.Message)
					require.False(t, cli.Next())
					require.ErrorContains(t, cli.Err(), tc.code)
					require.NoError(t, cli.Close())
					_, err := c.ResponsesNew(ctx, params)
					require.ErrorContains(t, err, tc.code)
				}
			}
			stream := c.ResponsesNewStreaming(context.Background(), params)
			defer stream.Close()
			if tc.prefix != "" {
				require.True(t, stream.Next())
				require.Equal(t, "response.created", stream.Current().Type)
			}
			if tc.prefix != "" && tc.code != "" {
				require.True(t, stream.Next())
				e := stream.Current()
				require.Equal(t, "response.failed", e.Type)
				require.Equal(t, int64(1), e.SequenceNumber)
				require.Equal(t, "resp_x", e.Response.ID)
				require.Equal(t, tc.code, gjson.Get(e.RawJSON(), "response.error.code").String())
				require.NotContains(t, e.RawJSON(), "private")
			}
			require.False(t, stream.Next())
			var api *openai.Error
			if tc.code == "" {
				require.Error(t, stream.Err())
				require.NotErrorAs(t, stream.Err(), &api)
				return
			}
			require.ErrorAs(t, stream.Err(), &api)
			require.Equal(t, http.StatusBadRequest, api.StatusCode)
			require.Contains(t, stream.Err().Error(), tc.code)
			require.NotContains(t, stream.Err().Error(), "blocked")
			resp, err := c.ResponsesNew(context.Background(), params)
			require.Nil(t, resp)
			require.ErrorAs(t, err, &api)
			require.Equal(t, tc.code, api.Code)
		})
	}
}
