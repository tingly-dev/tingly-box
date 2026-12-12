package claude_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/claude/fixture"
	"github.com/tingly-dev/tingly-box/agentboot/process"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// sessionStateStream is a real CLI 2.1.337 stream with
// CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS=1: the answer to initialize, a turn,
// then a turn with an approval (paths scrubbed, init's lists emptied).
const sessionStateStream = "testdata/claude-2.1.337-session-state.jsonl"

func readStream(t *testing.T) []map[string]any {
	t.Helper()
	f, err := os.Open(sessionStateStream)
	require.NoError(t, err)
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var m map[string]any
		require.NoError(t, json.Unmarshal(sc.Bytes(), &m))
		out = append(out, m)
	}
	require.NoError(t, sc.Err())
	return out
}

func TestTransport_AgentStateFromTheCLIStream(t *testing.T) {
	tr := claude.NewTransport()
	var got []string
	for _, m := range readStream(t) {
		typ, _ := m["type"].(string)
		state, awaiting, ok := tr.AgentState(protocol.Event{Type: typ, Data: m})
		if !ok {
			continue
		}
		name := string(state)
		if awaiting {
			name = "awaiting"
		}
		got = append(got, name)
	}
	assert.Equal(t, []string{"running", "idle", "running", "awaiting", "running", "idle"}, got)
}

func TestTransport_HandshakeStateFromTheCLIAnswer(t *testing.T) {
	tr := claude.NewTransport()
	first := readStream(t)[0]
	body := first["response"].(map[string]any)["response"].(map[string]any)
	state, info, ok := tr.HandshakeState(body)
	require.True(t, ok)
	assert.Equal(t, agentboot.SessionStateIdle, state)
	assert.Equal(t, "2.1.337", info["claude_code_version"])
	assert.Contains(t, info, "pid")

	_, _, ok = tr.HandshakeState(map[string]any{})
	assert.False(t, ok, "an answer without session_state (an older CLI) has no state")

	wire := tr.EncodeHandshake("agentboot_ctl_1").(map[string]any)
	assert.Equal(t, "control_request", wire["type"])
	assert.Equal(t, map[string]any{"subtype": "initialize"}, wire["request"])
}

// The real stream replayed through a persistent session: the CLI's state
// reports agree with the session's own at every step, and none of them
// reaches the consumer.
func TestPersistentSession_AgentStateAgreesOnARealStream(t *testing.T) {
	hook := logtest.NewGlobal()
	level := logrus.GetLevel()
	logrus.SetLevel(logrus.DebugLevel)
	t.Cleanup(func() { logrus.SetLevel(level); hook.Reset() })

	var script fixture.Script
	for _, m := range readStream(t) {
		switch m["type"] {
		case "control_response":
			// The fixture answers initialize itself, as the CLI does.
		case "control_request":
			req := m["request"].(map[string]any)
			input, _ := req["input"].(map[string]any)
			script = append(script, fixture.PermissionRequest(m["request_id"].(string), req["tool_name"].(string), input))
		default:
			script = append(script, fixture.Raw(m))
		}
	}
	factory := fixture.Factory(script)
	agent := claude.NewAgentWithFactory(claude.Config{}, factory)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := agent.Open(ctx, "hello", agentboot.ExecutionOptions{SessionID: "s1"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close(context.Background()) })

	turns := 0
	for turns < 2 {
		select {
		case ev := <-s.Events():
			switch e := ev.(type) {
			case agentboot.ApprovalRequestEvent:
				require.NoError(t, s.Respond(e.ID, agentboot.ApprovalResponse{Approved: true}))
			case agentboot.TurnCompleteEvent:
				turns++
			case agentboot.MessageEvent:
				if sm, ok := e.Raw.(*claude.SystemMessage); ok {
					assert.NotEqual(t, "session_state_changed", sm.SubType, "a state report reached the consumer")
				}
			}
		case <-ctx.Done():
			t.Fatal("the replayed turns never completed")
		}
	}
	// The last report (idle) follows the second turn's result.
	require.Eventually(t, func() bool { return count(hook, "agentboot: agent state agrees with the session's") == 6 }, 2*time.Second, 10*time.Millisecond)
	assert.Zero(t, count(hook, "agentboot: agent state differs from the session's own (observed only)"))
	require.Eventually(t, func() bool { return count(hook, "agentboot: agent handshake") == 1 }, 2*time.Second, 10*time.Millisecond)

	spec := factory.(*process.FakeFactory).Starts()[0]
	assert.True(t, slices.Contains(spec.Env, "CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS=1"))
}

func count(hook *logtest.Hook, msg string) int {
	n := 0
	for _, e := range hook.AllEntries() {
		if e.Message == msg {
			n++
		}
	}
	return n
}
