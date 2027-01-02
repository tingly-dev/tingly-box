package typ

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeCodeClientHints_Safeguards(t *testing.T) {
	hints := func(raw string) ClaudeCodeClientHints {
		return ClaudeCodeClientHints{BodyExtras: ExtractClaudeCodeBodyExtras([]byte(`{"safeguards":` + raw + `}`))}
	}

	got := hints(`[{"type":"dangerous_tool_use","classifier_context":{"permission_mode":"auto"}}]`).Safeguards()
	require.Len(t, got, 1)
	assert.Equal(t, SafeguardTypeDangerousToolUse, got[0].Type)
	assert.JSONEq(t, `{"permission_mode":"auto"}`, string(got[0].ClassifierContext))

	legacy := hints(`[{"type":"auto_mode"}]`).Safeguards()
	require.Len(t, legacy, 1)
	assert.Equal(t, SafeguardTypeAutoMode, legacy[0].Type)
	assert.Empty(t, legacy[0].ClassifierContext)

	future := hints(`[{"type":"future_type"}]`).Safeguards()
	require.Len(t, future, 1, "unknown types are kept")

	assert.Nil(t, hints(`[]`).Safeguards())
	assert.Nil(t, hints(`{"not":"a list"}`).Safeguards())
	assert.Nil(t, ClaudeCodeClientHints{}.Safeguards())
	assert.Nil(t, ClaudeCodeClientHints{BodyExtras: map[string]json.RawMessage{"resumption": json.RawMessage(`{}`)}}.Safeguards())
}
