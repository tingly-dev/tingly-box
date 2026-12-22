package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
)

func Test_AnthropicUnMarshal(t *testing.T) {
	for _, d := range testdata {
		r := AnthropicBetaMessagesRequest{}

		err := json.Unmarshal([]byte(d), &r)
		if err != nil {
			t.Error(err)
		}
		last := r.Messages[len(r.Messages)-1]
		content := ""
		for _, block := range msgparam.BetaContent(last) {
			for _, tb := range block.OfToolResult.Content {
				content = tb.OfText.Text
			}
		}

		bs, err := json.MarshalIndent(r, "  ", "  ")
		t.Log(string(bs))
		assert.True(t, strings.Contains(content, "上海"))
		assert.True(t, strings.Contains(string(bs), "stream\": true"))
	}
}

// "stream" is the wrapper's flag, not a param extra: it must not ride along in
// the SDK params (and so to the provider) while the sampling extras still do.
func TestAnthropicRequestStreamIsNotAParamExtra(t *testing.T) {
	body := `{"model":"m","max_tokens":8,"stream":true,"temperature":0.5,"messages":[{"role":"user","content":"hi"}]}`

	var beta AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(body), &beta))
	assert.True(t, beta.Stream)
	assert.NotContains(t, beta.ExtraFields(), "stream")
	assert.Equal(t, 0.5, beta.ExtraFields()["temperature"])
	params, err := json.Marshal(beta.BetaMessageNewParams)
	require.NoError(t, err)
	assert.NotContains(t, string(params), `"stream"`)
	wrapped, err := json.Marshal(&beta)
	require.NoError(t, err)
	assert.Contains(t, string(wrapped), `"stream":true`)

	var v1 AnthropicMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(body), &v1))
	assert.True(t, v1.Stream)
	assert.NotContains(t, v1.ExtraFields(), "stream")
	assert.Equal(t, 0.5, v1.ExtraFields()["temperature"])
}

var testdata []string

func init() {
	testdata = []string{`
{
  "model": "claude-sonnet-4-20250514",
  "max_tokens": 1024,
  "stream": true,
  "tools": [
    {
      "name": "get_weather",
      "description": "获取指定城市的实时天气信息",
      "input_schema": {
        "type": "object",
        "properties": {
          "city": {
            "type": "string",
            "description": "城市名称，例如：北京、上海"
          },
          "unit": {
            "type": "string",
            "enum": ["celsius", "fahrenheit"],
            "description": "温度单位"
          }
        },
        "required": ["city"]
      }
    }
  ],
  "messages": [
    {
      "role": "user",
      "content": "上海今天天气怎么样？"
    },
    {
      "role": "assistant",
      "content": [
        {
          "type": "text",
          "text": "我来帮你查询上海的天气。"
        },
        {
          "type": "tool_use",
          "id": "toolu_01XQmkbAr2PVKdKPkrCmNsqG",
          "name": "get_weather",
          "input": {
            "city": "上海",
            "unit": "celsius"
          }
        }
      ]
    },
    {
      "role": "user",
      "content": [
        {
          "type": "tool_result",
          "tool_use_id": "toolu_01XQmkbAr2PVKdKPkrCmNsqG",
          "content": [
            {
              "type": "text",
              "text": "{\"city\": \"上海\", \"temperature\": 22, \"unit\": \"celsius\", \"condition\": \"多云\", \"humidity\": 68, \"wind\": \"东南风 3级\"}"
            }
          ]
        }
      ]
    }
  ]
}
`,
		`
{
  "model": "claude-sonnet-4-20250514",
  "max_tokens": 1024,
  "stream": true,
  "tools": [
    {
      "name": "get_weather",
      "description": "获取指定城市的实时天气信息",
      "input_schema": {
        "type": "object",
        "properties": {
          "city": {
            "type": "string",
            "description": "城市名称，例如：北京、上海"
          },
          "unit": {
            "type": "string",
            "enum": ["celsius", "fahrenheit"],
            "description": "温度单位"
          }
        },
        "required": ["city"]
      }
    }
  ],
  "messages": [
    {
      "role": "user",
      "content": "上海今天天气怎么样？"
    },
    {
      "role": "assistant",
      "content": [
        {
          "type": "text",
          "text": "我来帮你查询上海的天气。"
        },
        {
          "type": "tool_use",
          "id": "toolu_01XQmkbAr2PVKdKPkrCmNsqG",
          "name": "get_weather",
          "input": {
            "city": "上海",
            "unit": "celsius"
          }
        }
      ]
    },
    {
      "role": "user",
      "content": [
        {
          "type": "tool_result",
          "tool_use_id": "toolu_01XQmkbAr2PVKdKPkrCmNsqG",
          "content": "{\"city\": \"上海\", \"temperature\": 22, \"unit\": \"celsius\", \"condition\": \"多云\", \"humidity\": 68, \"wind\": \"东南风 3级\"}"
        }
      ]
    }
  ]
}
`,
	}
}

func TestRestoreSamplingExtrasSkipsNull(t *testing.T) {
	raw := []byte(`{"model":"claude-sonnet","max_tokens":8,
		"messages":[{"role":"user","content":"hi"}],
		"temperature":null,"top_p":0.5}`)
	var r AnthropicMessagesRequest
	require.NoError(t, json.Unmarshal(raw, &r))
	extras := r.ExtraFields()
	_, hasTemp := extras["temperature"]
	assert.False(t, hasTemp, "a null temperature means unset and must not be forwarded")
	assert.Equal(t, 0.5, extras["top_p"])

	out, err := json.Marshal(r.MessageNewParams)
	require.NoError(t, err)
	assert.NotContains(t, string(out), `"temperature"`)
}
