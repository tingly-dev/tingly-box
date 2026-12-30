package fetcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
)

// GLM Coding Plan reset cards. The endpoints are the BigModel console's own
// (not documented, not in the public API reference); the contract below comes
// from community clients that use them (see .design/provider-rewards.md).
const (
	glmRoot          = "https://open.bigmodel.cn"
	glmResetListPath = "/api/biz/customer-package-reset/list?targetType=PERSONAL"
	glmResetUsePath  = "/api/biz/customer-package-reset/use"
)

// glmResetCard is one reset card. Field names are not documented, so the
// reader below accepts the spellings seen in the wild and keeps what it does
// not recognise out of the decision.
type glmResetCard struct {
	ID        string // record id, as sent back to the use endpoint
	idNumeric bool   // the upstream id is a number and is sent as one
	ResetType string // upstream's own value, sent back unchanged
	GrantType string // upstream's own value, sent back unchanged
	Scope     string // "weekly" or "5h", for display and confirmation
	ExpiresAt time.Time
	Available bool
}

// glmResetEnvelope is the common {code, msg, success, data} wrapper.
type glmResetEnvelope struct {
	Code    int             `json:"code"`
	Msg     string          `json:"msg"`
	Message string          `json:"message"`
	Success *bool           `json:"success"`
	Data    json.RawMessage `json:"data"`
}

func (e glmResetEnvelope) ok() bool {
	if e.Success != nil {
		return *e.Success
	}
	return e.Code == 0 || e.Code == 200
}

func (e glmResetEnvelope) text() string {
	if e.Msg != "" {
		return e.Msg
	}
	return e.Message
}

// parseGLMResetCards reads the list response. An unrecognised shape is an
// error, not "no cards": showing nothing for a card the user holds is the
// exact failure this reader exists to prevent.
func parseGLMResetCards(body []byte, now time.Time) ([]glmResetCard, error) {
	var env glmResetEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode reset cards: %w", err)
	}
	if !env.ok() {
		return nil, fmt.Errorf("reset cards: %s", env.text())
	}
	// rows may be partial with err set: one unreadable window bucket must not
	// hide the cards read from the other.
	rows, err := glmResetRows(env.Data)
	cards := make([]glmResetCard, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, readGLMResetCard(row.fields, row.resetType, now))
	}
	return cards, err
}

// glmResetBuckets are the per-window lists the console returns today
// (2026-12, same on open.bigmodel.cn and api.z.ai):
//
//	data: {"fiveHourResets":[{recordId, available, expireTime, grantType}], "weekResets":[...]}
//
// A record there carries no resetType; the bucket's value is what the use
// endpoint takes for it.
var glmResetBuckets = []struct{ key, resetType string }{
	{"fiveHourResets", "FIVE_HOUR"},
	{"weekResets", "WEEK"},
}

// glmResetListKeys are the older single-list spellings, still accepted.
var glmResetListKeys = []string{"list", "records", "rows", "items", "resets", "data"}

type glmResetRow struct {
	fields    map[string]any
	resetType string // from the bucket; "" when the row must carry its own
}

// glmResetRows finds the cards: the window buckets of data, data itself as an
// array, or an array under a list-like key of data. Empty or null lists are
// no cards. Errors name the field and the JSON type found there.
func glmResetRows(data json.RawMessage) ([]glmResetRow, error) {
	switch jsonKind(data) {
	case "null":
		return nil, nil
	case "array":
		rows, err := glmResetArray("data", data, "")
		return rows, err
	case "object":
	default:
		return nil, fmt.Errorf("reset cards: data is %s, want an object or an array", jsonKind(data))
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("reset cards: decode data: %w", err)
	}

	var rows []glmResetRow
	var errs []error
	found := false
	for _, b := range glmResetBuckets {
		raw, ok := obj[b.key]
		if !ok {
			continue
		}
		found = true
		got, err := glmResetArray("data."+b.key, raw, b.resetType)
		rows = append(rows, got...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if found {
		return rows, errors.Join(errs...)
	}

	for _, key := range glmResetListKeys {
		if raw, ok := obj[key]; ok {
			return glmResetArray("data."+key, raw, "")
		}
	}
	if len(obj) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return nil, fmt.Errorf("reset cards: no card list in data (keys: %s; want fiveHourResets/weekResets or list)", strings.Join(keys, ", "))
}

// glmResetArray reads one list of card objects; null is an empty list.
func glmResetArray(field string, raw json.RawMessage, resetType string) ([]glmResetRow, error) {
	switch kind := jsonKind(raw); kind {
	case "null":
		return nil, nil
	case "array":
	default:
		return nil, fmt.Errorf("reset cards: %s is %s, want an array", field, kind)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("reset cards: decode %s: %w", field, err)
	}
	rows := make([]glmResetRow, 0, len(items))
	var errs []error
	for i, item := range items {
		var fields map[string]any
		if kind := jsonKind(item); kind != "object" {
			errs = append(errs, fmt.Errorf("reset cards: %s[%d] is %s, want an object", field, i, kind))
			continue
		}
		if err := json.Unmarshal(item, &fields); err != nil {
			errs = append(errs, fmt.Errorf("reset cards: decode %s[%d]: %w", field, i, err))
			continue
		}
		rows = append(rows, glmResetRow{fields: fields, resetType: resetType})
	}
	return rows, errors.Join(errs...)
}

// jsonKind names the JSON type of raw for error messages; empty is "null".
func jsonKind(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "null"
	}
	switch raw[0] {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "a string"
	case 't', 'f':
		return "a boolean"
	case 'n':
		return "null"
	default:
		return "a number"
	}
}

func readGLMResetCard(row map[string]any, bucketType string, now time.Time) glmResetCard {
	card := glmResetCard{}
	for _, key := range []string{"recordId", "id", "record_id"} {
		if v, ok := row[key]; ok && v != nil {
			switch id := v.(type) {
			case float64:
				card.ID = strconv.FormatInt(int64(id), 10)
				card.idNumeric = true
			case string:
				card.ID = id
				_, err := strconv.ParseInt(id, 10, 64)
				card.idNumeric = err == nil
			}
			break
		}
	}
	card.ResetType = glmString(row, "resetType", "type", "reset_type")
	if card.ResetType == "" {
		card.ResetType = bucketType
	}
	card.GrantType = glmString(row, "grantType", "grant_type")
	upper := strings.ToUpper(card.ResetType)
	switch {
	case strings.Contains(upper, "WEEK"):
		card.Scope = "weekly"
	case strings.Contains(upper, "FIVE") || strings.Contains(upper, "5"):
		card.Scope = "5h"
	default:
		card.Scope = strings.ToLower(card.ResetType)
	}
	card.ExpiresAt = glmTime(row, "expireTime", "expiredTime", "expiresAt", "expireAt", "endTime", "validEndTime", "expire_time")

	status := strings.ToUpper(glmString(row, "status", "state", "useStatus"))
	spent := false
	switch status { // whole words: "UNUSED" is not "USED"
	case "USED", "EXPIRED", "INVALID", "CONSUMED", "REVOKED":
		spent = true
	}
	if avail, ok := row["available"].(bool); ok && !avail {
		spent = true
	}
	card.Available = card.ID != "" && !spent && (card.ExpiresAt.IsZero() || card.ExpiresAt.After(now))
	return card
}

func glmString(row map[string]any, keys ...string) string {
	for _, key := range keys {
		switch v := row[key].(type) {
		case string:
			if v != "" {
				return v
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		}
	}
	return ""
}

// glmTime reads an instant given as unix seconds, unix milliseconds, RFC 3339
// or the console's "2006-01-02 15:04:05" (UTC+8, as the console shows it).
func glmTime(row map[string]any, keys ...string) time.Time {
	cst := time.FixedZone("CST", 8*3600)
	for _, key := range keys {
		switch v := row[key].(type) {
		case float64:
			if v > 1e11 {
				return time.UnixMilli(int64(v))
			}
			if v > 0 {
				return time.Unix(int64(v), 0)
			}
		case string:
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				return t
			}
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", v, cst); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

// glmResetRequest sends one reset-card request. The key goes in the
// authorization header bare, without "Bearer": that is how the console's own
// requests carry it, unlike the monitor endpoint the quota fetch uses.
func (f *GLMFetcher) glmResetRequest(ctx context.Context, provider *ai.Provider, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint(f.baseURL, glmRoot, path), body)
	if err != nil {
		return 0, nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", provider.GetAccessToken())
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := quota.NewHTTPClient(provider.ProxyURL, 30*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read response: %w", err)
	}
	return resp.StatusCode, data, nil
}

func (f *GLMFetcher) listResetCards(ctx context.Context, provider *ai.Provider) ([]glmResetCard, error) {
	status, body, err := f.glmResetRequest(ctx, provider, http.MethodGet, glmResetListPath, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("reset cards: status %d", status)
	}
	return parseGLMResetCards(body, time.Now())
}

// addResetCards puts each available card beside the other one-shot rewards
// (Codex's reset credits do the same): a card is spent, not refilled, so it
// carries no reset time and its expiry is when it is lost.
func addGLMResetCards(usage *quota.ProviderUsage, cards []glmResetCard) {
	for _, c := range cards {
		if !c.Available {
			continue
		}
		label := "Weekly reset card"
		if c.Scope == "5h" {
			label = "5-hour reset card"
		} else if c.Scope != "weekly" {
			label = "Reset card"
		}
		// Only available cards are listed, so "available" is not repeated here.
		desc := ""
		if !c.ExpiresAt.IsZero() {
			desc = fmt.Sprintf("Expire %s", c.ExpiresAt.Format("2006-01-02"))
		}
		bd := usage.AddBreakdown("reset-card-"+c.ID, label, "resource", &quota.UsageWindow{
			Type:        quota.WindowTypeBalance,
			Used:        0,
			Limit:       1,
			Unit:        quota.UsageUnitCredits,
			Label:       "available",
			Description: desc,
		})
		bd.Redeem = &quota.UsageRedeem{ID: c.ID, Scope: c.Scope}
	}
}

// Redeem spends one reset card. It is irreversible, so: the id must be an
// available card in a fresh list; the request is sent once and never retried;
// and an answer that is not a clear yes or no is "unconfirmed", never a guess.
func (f *GLMFetcher) Redeem(ctx context.Context, provider *ai.Provider, rewardID string) (string, error) {
	if err := f.Validate(provider); err != nil {
		return "", err
	}
	// A partly readable list still identifies a card read from a good bucket.
	cards, listErr := f.listResetCards(ctx, provider)
	var card *glmResetCard
	for i := range cards {
		if cards[i].ID == rewardID && cards[i].Available {
			card = &cards[i]
			break
		}
	}
	if card == nil {
		if listErr != nil {
			return "", fmt.Errorf("read reset cards before spending: %w", listErr)
		}
		return "", quota.ErrRewardNotFound
	}

	var recordID any = card.ID
	if card.idNumeric {
		n, _ := strconv.ParseInt(card.ID, 10, 64)
		recordID = n
	}
	// grantType is the record's own value (z.ai made it required in late
	// 2026 and lists "GLOBAL"); "DIRECT" is the older community default.
	grantType := card.GrantType
	if grantType == "" {
		grantType = "DIRECT"
	}
	status, body, err := f.glmResetRequest(ctx, provider, http.MethodPost, glmResetUsePath, map[string]any{
		"targetType": "PERSONAL",
		"resetType":  card.ResetType,
		"recordId":   recordID,
		"grantType":  grantType,
		"requestId":  uuid.NewString(),
	})
	if err != nil {
		// Sent, outcome unknown.
		return "", fmt.Errorf("%w: %v", quota.ErrRedeemUnconfirmed, err)
	}
	switch {
	case status >= 500:
		return "", fmt.Errorf("%w: status %d", quota.ErrRedeemUnconfirmed, status)
	case status != http.StatusOK:
		return "", fmt.Errorf("%w: status %d", quota.ErrRedeemRejected, status)
	}
	var env glmResetEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return "", fmt.Errorf("%w: unreadable answer", quota.ErrRedeemUnconfirmed)
	}
	if !env.ok() {
		// HTTP 200 with success:false is a business refusal (a spent card).
		return "", fmt.Errorf("%w: %s", quota.ErrRedeemRejected, env.text())
	}
	logrus.WithField("provider_uuid", provider.UUID).Info("glm reset card spent")
	return env.text(), nil
}

var _ quota.Redeemer = (*GLMFetcher)(nil)
