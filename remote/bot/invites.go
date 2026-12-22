// invites.go implements group-scoped invite codes: the operator mints one for
// a group in the Web, and a member of that group redeems it with /bind CODE to
// become a GroupActor — without the operator having to know the member's
// platform ID first.
//
// It is deliberately separate from imbot/core's PairingManager. Pairing is one
// code per bot that binds a whole DirectChat; sharing it with groups would let
// a DM code add its holder to any group the bot is in. A group invite is bound
// to one (bot, group), single-use, short-lived, and grants only the permissions
// AddGroupActor seeds (start + approve, never privileged).
//
// Codes live in memory: a process restart invalidates outstanding invites, the
// same trade the TOFU pairing code makes. Failed redemptions are counted per
// (bot, group, sender), so one member's guesses cannot lock anyone else out.

package bot

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
)

// Sentinel errors returned by GroupInviteManager.Verify. Missing, expired and
// mismatched codes are distinct internally but must map to one user-facing
// "invalid or expired" reply, so a member cannot probe whether a code exists.
var (
	ErrGroupInviteMissing  = errors.New("no group invite is active")
	ErrGroupInviteExpired  = errors.New("group invite has expired")
	ErrGroupInviteMismatch = errors.New("group invite code does not match")
	ErrGroupInviteLocked   = errors.New("too many failed invite attempts, try again later")
)

// Defaults for a group invite. Fifteen minutes is long enough for an operator
// to post the code in a group and a member to type it, and short enough that a
// leaked code is not a lasting grant.
const (
	DefaultGroupInviteTTL      = 15 * time.Minute
	DefaultGroupInviteCodeLen  = 8
	DefaultGroupInviteMaxFails = 5
	DefaultGroupInviteLockout  = 10 * time.Minute
)

// GroupInvite is one active invite for a (bot, group). The cleartext Code is
// returned only while it is active; Verify blanks it on the returned copy so a
// log or an error path cannot accidentally record it.
type GroupInvite struct {
	ID        string    `json:"id"`
	Code      string    `json:"code,omitempty"`
	BotUUID   string    `json:"bot_uuid"`
	GroupID   string    `json:"group_id"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type groupInviteAttempts struct {
	fails       int
	lockedUntil time.Time
}

// GroupInviteManager owns the in-memory group invite state.
type GroupInviteManager struct {
	mu       sync.Mutex
	invites  map[string]GroupInvite          // bot\x00group -> active invite
	attempts map[string]*groupInviteAttempts // bot\x00group\x00actor -> failures
	ttl      time.Duration
	codeLen  int
	maxFails int
	lockout  time.Duration
	rng      io.Reader
	now      func() time.Time
}

// GroupInviteOption configures GroupInviteManager construction.
type GroupInviteOption func(*GroupInviteManager)

// WithGroupInviteTTL sets how long a minted code stays valid.
func WithGroupInviteTTL(d time.Duration) GroupInviteOption {
	return func(m *GroupInviteManager) {
		if d > 0 {
			m.ttl = d
		}
	}
}

// WithGroupInviteCodeLength sets the number of base32 characters.
func WithGroupInviteCodeLength(n int) GroupInviteOption {
	return func(m *GroupInviteManager) {
		if n >= 4 {
			m.codeLen = n
		}
	}
}

// WithGroupInviteMaxFails sets the failure threshold before a lockout.
func WithGroupInviteMaxFails(n int) GroupInviteOption {
	return func(m *GroupInviteManager) {
		if n >= 1 {
			m.maxFails = n
		}
	}
}

// WithGroupInviteLockout sets how long a sender stays locked after the
// threshold.
func WithGroupInviteLockout(d time.Duration) GroupInviteOption {
	return func(m *GroupInviteManager) {
		if d > 0 {
			m.lockout = d
		}
	}
}

// WithGroupInviteRand overrides the entropy source (tests).
func WithGroupInviteRand(r io.Reader) GroupInviteOption {
	return func(m *GroupInviteManager) {
		if r != nil {
			m.rng = r
		}
	}
}

// WithGroupInviteClock overrides the time source (tests).
func WithGroupInviteClock(now func() time.Time) GroupInviteOption {
	return func(m *GroupInviteManager) {
		if now != nil {
			m.now = now
		}
	}
}

// NewGroupInviteManager constructs a manager with the production defaults.
func NewGroupInviteManager(opts ...GroupInviteOption) *GroupInviteManager {
	m := &GroupInviteManager{
		invites:  make(map[string]GroupInvite),
		attempts: make(map[string]*groupInviteAttempts),
		ttl:      DefaultGroupInviteTTL,
		codeLen:  DefaultGroupInviteCodeLen,
		maxFails: DefaultGroupInviteMaxFails,
		lockout:  DefaultGroupInviteLockout,
		rng:      rand.Reader,
		now:      func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func groupInviteKey(botUUID, groupID string) string {
	return botUUID + "\x00" + groupID
}

func groupInviteAttemptKey(botUUID, groupID, actorID string) string {
	return groupInviteKey(botUUID, groupID) + "\x00" + actorID
}

// Mint creates a fresh invite for the group, replacing any previous one (the
// Web's "rotate"). Attempt failures for the group are cleared so a member who
// mistyped the previous code can try the new one immediately.
func (m *GroupInviteManager) Mint(botUUID, groupID, createdBy string) (GroupInvite, error) {
	if m == nil || botUUID == "" || groupID == "" {
		return GroupInvite{}, ErrGroupInviteMissing
	}
	now := m.now()
	invite := GroupInvite{
		ID:        m.newID(),
		Code:      m.generateCode(),
		BotUUID:   botUUID,
		GroupID:   groupID,
		CreatedBy: createdBy,
		CreatedAt: now,
		ExpiresAt: now.Add(m.ttl),
	}
	m.mu.Lock()
	m.invites[groupInviteKey(botUUID, groupID)] = invite
	m.clearAttemptsLocked(groupInviteKey(botUUID, groupID) + "\x00")
	m.mu.Unlock()
	return invite, nil
}

// Current returns the active invite for the group, expiring it on read.
func (m *GroupInviteManager) Current(botUUID, groupID string) (GroupInvite, bool) {
	if m == nil || botUUID == "" || groupID == "" {
		return GroupInvite{}, false
	}
	key := groupInviteKey(botUUID, groupID)
	m.mu.Lock()
	defer m.mu.Unlock()
	invite, ok := m.invites[key]
	if !ok {
		return GroupInvite{}, false
	}
	if !m.now().Before(invite.ExpiresAt) {
		delete(m.invites, key)
		return GroupInvite{}, false
	}
	return invite, true
}

// Revoke discards the group's invite and its failure state. It reports
// whether an invite was active.
func (m *GroupInviteManager) Revoke(botUUID, groupID string) bool {
	if m == nil || botUUID == "" || groupID == "" {
		return false
	}
	key := groupInviteKey(botUUID, groupID)
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.invites[key]
	delete(m.invites, key)
	m.clearAttemptsLocked(key + "\x00")
	return ok
}

// Verify checks candidate for the group and, on success, consumes the invite
// (single-use). Failures are counted per (bot, group, actor); the returned
// invite has its code blanked.
func (m *GroupInviteManager) Verify(botUUID, groupID, actorID, candidate string) (GroupInvite, error) {
	if m == nil || botUUID == "" || groupID == "" || actorID == "" {
		return GroupInvite{}, ErrGroupInviteMissing
	}
	key := groupInviteKey(botUUID, groupID)
	attemptKey := groupInviteAttemptKey(botUUID, groupID, actorID)
	candidate = strings.ToUpper(strings.TrimSpace(candidate))

	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()

	if att := m.attempts[attemptKey]; att != nil && now.Before(att.lockedUntil) {
		return GroupInvite{}, ErrGroupInviteLocked
	}

	invite, ok := m.invites[key]
	if !ok {
		m.recordFailureLocked(attemptKey, now)
		return GroupInvite{}, ErrGroupInviteMissing
	}
	if !now.Before(invite.ExpiresAt) {
		delete(m.invites, key)
		m.recordFailureLocked(attemptKey, now)
		return GroupInvite{}, ErrGroupInviteExpired
	}

	expected := []byte(invite.Code)
	got := []byte(candidate)
	maxLen := len(expected)
	if len(got) > maxLen {
		maxLen = len(got)
	}
	exp := make([]byte, maxLen)
	cand := make([]byte, maxLen)
	copy(exp, expected)
	copy(cand, got)
	if subtle.ConstantTimeCompare(exp, cand) != 1 || len(expected) != len(got) {
		m.recordFailureLocked(attemptKey, now)
		return GroupInvite{}, ErrGroupInviteMismatch
	}

	// Success: consume the code and the sender's failure state.
	delete(m.invites, key)
	delete(m.attempts, attemptKey)
	invite.Code = ""
	return invite, nil
}

func (m *GroupInviteManager) recordFailureLocked(attemptKey string, now time.Time) {
	att := m.attempts[attemptKey]
	if att == nil {
		att = &groupInviteAttempts{}
		m.attempts[attemptKey] = att
	}
	// A previous lockout has elapsed: start a fresh window.
	if !att.lockedUntil.IsZero() && !now.Before(att.lockedUntil) {
		att.fails = 0
		att.lockedUntil = time.Time{}
	}
	att.fails++
	if att.fails >= m.maxFails {
		att.lockedUntil = now.Add(m.lockout)
		att.fails = 0
	}
}

func (m *GroupInviteManager) clearAttemptsLocked(prefix string) {
	for key := range m.attempts {
		if strings.HasPrefix(key, prefix) {
			delete(m.attempts, key)
		}
	}
}

// generateCode mirrors the TOFU pairing code shape: base32 without padding,
// uppercased, easy-to-confuse characters replaced, a dash in the middle once
// the code is long enough to read.
func (m *GroupInviteManager) generateCode() string {
	n := (m.codeLen*5 + 7) / 8
	if n < 5 {
		n = 5
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(m.rng, buf); err != nil {
		now := m.now().UnixNano()
		for i := range buf {
			buf[i] = byte(now >> (uint(i%8) * 8))
		}
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
	enc = strings.ToUpper(enc)
	enc = strings.NewReplacer("0", "Z", "1", "Y", "8", "X").Replace(enc)
	if len(enc) > m.codeLen {
		enc = enc[:m.codeLen]
	}
	if m.codeLen >= 8 {
		mid := m.codeLen / 2
		return enc[:mid] + "-" + enc[mid:]
	}
	return enc
}

func (m *GroupInviteManager) newID() string {
	buf := make([]byte, 6)
	if _, err := io.ReadFull(m.rng, buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}
