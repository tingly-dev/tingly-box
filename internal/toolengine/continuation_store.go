package toolengine

import (
	"fmt"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

const (
	continuationTTL = 10 * time.Minute
	// continuationSweepInterval is how often the sweeper drops expired rounds.
	// A round whose follow-up never comes (the client gave up, the session
	// ended) is otherwise only removed when its own key is touched again.
	continuationSweepInterval = time.Minute
	// continuationMaxEntries caps the store. Each entry holds a whole mixed
	// round (tool results included), so a burst of abandoned sessions must not
	// grow it without bound inside one TTL. At the cap, put evicts the round
	// closest to expiry.
	continuationMaxEntries = 1024
)

type continuationItem struct {
	Segment   any
	ExpiresAt time.Time
}

type continuationStore struct {
	mu    sync.Mutex
	items map[string]continuationItem

	ttl           time.Duration
	sweepInterval time.Duration
	maxEntries    int
	now           func() time.Time
	// sweeping is true while the sweeper goroutine runs. It runs only while
	// the store holds entries, so an idle store costs no goroutine.
	sweeping bool
}

func newContinuationStore() *continuationStore {
	return &continuationStore{
		items:         make(map[string]continuationItem),
		ttl:           continuationTTL,
		sweepInterval: continuationSweepInterval,
		maxEntries:    continuationMaxEntries,
		now:           time.Now,
	}
}

// continuationKey scopes a stored mixed round to one session and provider.
// The store is process-wide, so without a session there is no safe scope:
// the empty key disables storing and resuming.
func continuationKey(sessionID typ.SessionID, providerUUID string, adapterID string) string {
	if sessionID.Value == "" {
		return ""
	}
	return fmt.Sprintf("%s:%s|%s|%s", sessionID.Source, sessionID.Value, providerUUID, adapterID)
}

func (s *continuationStore) put(key string, segment any) {
	if s == nil || key == "" || segment == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if _, ok := s.items[key]; !ok && len(s.items) >= s.maxEntries {
		s.sweepLocked(now)
		if len(s.items) >= s.maxEntries {
			s.evictOldestLocked()
		}
	}
	s.items[key] = continuationItem{
		Segment:   segment,
		ExpiresAt: now.Add(s.ttl),
	}
	if !s.sweeping {
		s.sweeping = true
		go s.sweepLoop()
	}
}

// sweepLoop drops expired rounds every sweepInterval and exits once the
// store is empty; the next put starts it again.
func (s *continuationStore) sweepLoop() {
	ticker := time.NewTicker(s.sweepInterval)
	defer ticker.Stop()
	for range ticker.C {
		if !s.sweep() {
			return
		}
	}
}

// sweep drops expired rounds. It reports whether the sweeper should keep
// running, and clears sweeping when it should not.
func (s *continuationStore) sweep() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(s.now())
	if len(s.items) == 0 {
		s.sweeping = false
		return false
	}
	return true
}

func (s *continuationStore) sweepLocked(now time.Time) {
	for key, item := range s.items {
		if now.After(item.ExpiresAt) {
			delete(s.items, key)
		}
	}
}

// evictOldestLocked drops the round closest to expiry, which is the one
// stored first since every round gets the same TTL.
func (s *continuationStore) evictOldestLocked() {
	var oldestKey string
	var oldest time.Time
	for key, item := range s.items {
		if oldestKey == "" || item.ExpiresAt.Before(oldest) {
			oldestKey, oldest = key, item.ExpiresAt
		}
	}
	delete(s.items, oldestKey)
}

func (s *continuationStore) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

func (s *continuationStore) pop(key string) (any, bool) {
	if s == nil || key == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[key]
	if !ok {
		return nil, false
	}
	delete(s.items, key)
	if s.now().After(item.ExpiresAt) {
		return nil, false
	}
	return item.Segment, true
}

// popAnswered removes and returns the segment under key only when request is
// its follow-up (see continuationAnswered). Any other request leaves it for
// the follow-up, with its original expiry.
func (s *continuationStore) popAnswered(key string, request any) (any, bool) {
	if s == nil || key == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[key]
	if !ok {
		return nil, false
	}
	if s.now().After(item.ExpiresAt) {
		delete(s.items, key)
		return nil, false
	}
	if !continuationAnswered(item.Segment, request) {
		return nil, false
	}
	delete(s.items, key)
	return item.Segment, true
}

// continuationAnswered reports whether request carries a tool result for one
// of the calls in the segment's stored assistant turn, i.e. whether it is the
// client's follow-up to that mixed round.
func continuationAnswered(segment, request any) bool {
	calls := map[string]bool{}
	switch seg := segment.(type) {
	case []anthropic.BetaMessageParam:
		req, ok := request.(*anthropic.BetaMessageNewParams)
		if !ok || len(seg) == 0 {
			return false
		}
		for _, block := range msgparam.BetaContent(seg[0]) {
			if block.OfToolUse != nil {
				calls[block.OfToolUse.ID] = true
			}
		}
		for _, message := range req.Messages {
			for _, block := range msgparam.BetaContent(message) {
				if block.OfToolResult != nil && calls[block.OfToolResult.ToolUseID] {
					return true
				}
			}
		}
	case []openai.ChatCompletionMessageParamUnion:
		req, ok := request.(*openai.ChatCompletionNewParams)
		if !ok || len(seg) == 0 || seg[0].OfAssistant == nil {
			return false
		}
		for _, call := range seg[0].OfAssistant.ToolCalls {
			if call.OfFunction != nil {
				calls[call.OfFunction.ID] = true
			}
		}
		for _, message := range req.Messages {
			if message.OfTool != nil && calls[message.OfTool.ToolCallID] {
				return true
			}
		}
	}
	return false
}

var mixedContinuationStore = newContinuationStore()

func StoreOpenAIContinuationSegment(sessionID typ.SessionID, providerUUID string, segment []openai.ChatCompletionMessageParamUnion) {
	key := continuationKey(sessionID, providerUUID, "openai-chat")
	mixedContinuationStore.put(key, segment)
}

// PopOpenAIContinuationSegment returns the stored mixed round that req
// follows up on, if any.
func PopOpenAIContinuationSegment(sessionID typ.SessionID, providerUUID string, req *openai.ChatCompletionNewParams) ([]openai.ChatCompletionMessageParamUnion, bool) {
	key := continuationKey(sessionID, providerUUID, "openai-chat")
	seg, ok := mixedContinuationStore.popAnswered(key, req)
	if !ok {
		return nil, false
	}
	messages, ok := seg.([]openai.ChatCompletionMessageParamUnion)
	if !ok || len(messages) == 0 {
		return nil, false
	}
	return messages, true
}
