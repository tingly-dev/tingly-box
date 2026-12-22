package credentials

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools"
	"gorm.io/gorm"
)

// envRef is a ${VAR} reference: the value lives in the process environment,
// not in config, so there is nothing here to reveal.
var envRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)

// secretWords are the name segments that mark an MCP header or env entry as a
// secret; other entries (PATH, a log level, AUTH_MODE, Keep-Alive) are
// configuration. secretSuffixes also catch run-together names (PGPASSWORD,
// GITHUBTOKEN).
var (
	secretWords = map[string]bool{
		"token": true, "secret": true, "key": true, "apikey": true, "password": true, "passwd": true,
		"pwd": true, "authorization": true, "cookie": true, "credential": true, "credentials": true,
		"bearer": true, "pat": true,
	}
	secretSuffixes = []string{"password", "passwd", "token", "secret", "apikey"}
	nameSegments   = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

func secretName(name string) bool {
	for _, seg := range nameSegments.Split(strings.ToLower(name), -1) {
		if secretWords[seg] {
			return true
		}
		for _, suffix := range secretSuffixes {
			if strings.HasSuffix(seg, suffix) {
				return true
			}
		}
	}
	return false
}

// allRows is gorm's "no limit".
const allRows = -1

func status(v string) string {
	if strings.TrimSpace(v) == "" {
		return StatusUnset
	}
	return StatusSet
}

// --- System -----------------------------------------------------------------

func (h *Handler) systemRows() []Credential {
	cfg := h.deps.Config
	var rows []Credential
	if cfg != nil {
		for _, t := range []struct{ key, value, storage string }{
			{"user_token", cfg.GetUserToken(), "config.json · user_token"},
			{"model_token", cfg.GetModelToken(), "config.json · model_token"},
			{"mcp_token", cfg.GetMCPToken(), "config.json · mcp_token"},
		} {
			rows = append(rows, Credential{
				ID: "system:" + t.key, Group: "access", Key: t.key, Storage: t.storage,
				Status: status(t.value), Hint: hint(t.value), Revealable: t.value != "", Rotatable: true,
			})
		}
	}
	if store := h.deps.APITokens; store != nil {
		records, _, err := store.ListTokens("", nil, allRows, 0)
		if err == nil {
			for _, r := range records {
				st := StatusSet
				if !r.Enabled || r.RevokedAt != nil {
					st = StatusInvalid
				}
				// A revoked key stays dead whatever its string is.
				live := r.RevokedAt == nil
				rows = append(rows, Credential{
					ID: "sharing:" + strconv.FormatUint(uint64(r.ID), 10), Group: "sharing", Key: "sharing_key",
					Label: r.DisplayName, Ref: r.TeamID, Storage: "tingly.db · api_tokens",
					Status: st, Hint: hint(r.TokenID), LastUsedAt: r.LastUsedAt, Revealable: live, Rotatable: live,
				})
			}
		}
	}
	if m := h.remoteHosts(); m != nil {
		for _, hst := range m.List() {
			var flags []string
			if hst.HasToken {
				flags = append(flags, "token")
			}
			if hst.HasPassword {
				flags = append(flags, "password")
			}
			if hst.HasPassphrase {
				flags = append(flags, "passphrase")
			}
			st := StatusSet
			switch {
			case len(flags) == 0:
				st = StatusUnset
			case hst.State == remotehost.StateAuthFailed:
				st = StatusInvalid
			}
			rows = append(rows, Credential{
				ID: "remote:" + hst.ID, Group: "remote", Key: "remote_host", Label: hst.Name, Ref: hst.ID,
				Storage: "remote_hosts.secrets.json", Status: st, Flags: flags,
			})
		}
	}
	if cfg != nil {
		// Signing secrets are listed so they are known to exist, but are never
		// revealed, and their verifiers read them once at start: no rotation
		// here yet.
		rows = append(rows,
			Credential{ID: "signing:jwt_secret", Group: "signing", Key: "jwt_secret", Storage: "config.json · jwt_secret", Status: status(cfg.GetJWTSecret())},
			Credential{ID: "signing:api_token_secret", Group: "signing", Key: "api_token_secret", Storage: "config.json · multi_tenant.api_token_secret", Status: status(cfg.GetAPITokenSecret())},
		)
	}
	return rows
}

func (h *Handler) remoteHosts() *remotehost.Manager {
	if h.deps.RemoteHosts == nil {
		return nil
	}
	return h.deps.RemoteHosts()
}

// --- Tools ------------------------------------------------------------------

func (h *Handler) mcpSources() []typ.MCPSourceConfig {
	if h.deps.Config == nil {
		return nil
	}
	if rc := h.deps.Config.GetMCPRuntimeConfig(); rc != nil {
		return rc.Sources
	}
	return nil
}

func (h *Handler) toolRows() []Credential {
	rows := h.secretToolRows()
	if h.deps.GitHubSignedIn != nil {
		st := StatusUnset
		if h.deps.GitHubSignedIn() {
			st = StatusSet
		}
		rows = append(rows, Credential{ID: "github", Group: "github", Key: "github", Storage: "gh auth token", Status: st})
	}
	return rows
}

// secretToolRows are the tool rows that hold a stored value: everything but
// the gh login, whose check runs a subprocess.
func (h *Handler) secretToolRows() []Credential {
	var rows []Credential
	sources := h.mcpSources()
	for _, src := range sources {
		if src.ID == mcptools.ServerWebtoolsSourceID {
			rows = append(rows, webtoolRows(src)...)
		}
	}
	for _, src := range sources {
		if src.ID == mcptools.ServerWebtoolsSourceID || src.Origin == "builtin" {
			continue
		}
		rows = append(rows, mcpRows(src)...)
	}
	return append(rows, h.botRows()...)
}

// webtoolRows lists the keys that are stored, plus the key each selected
// source needs, so a missing one shows as Not set.
func webtoolRows(src typ.MCPSourceConfig) []Credential {
	needed := map[string]bool{}
	for _, tool := range []string{webtools.ToolWebSearch, webtools.ToolWebFetch} {
		if name, err := webtools.BackendName(src.Env, tool); err == nil {
			if k := webtools.KeyEnv(name); k != "" {
				needed[k] = true
			}
		}
	}
	var rows []Credential
	for _, k := range webtools.SecretEnvKeys() {
		raw := strings.TrimSpace(src.Env[k])
		if raw == "" && !needed[k] {
			continue
		}
		c := Credential{
			ID: "webtool:" + k, Group: "webtool", Key: "webtool_key", Field: k, Ref: src.ID,
			Storage: "config.json · mcp source " + src.ID + " · env " + k, Status: status(raw),
		}
		if envRef.MatchString(raw) {
			c.Hint = raw
		} else if raw != "" {
			c.Hint, c.Revealable = hint(raw), true
		}
		rows = append(rows, c)
	}
	return rows
}

func mcpRows(src typ.MCPSourceConfig) []Credential {
	label := src.Name
	if label == "" {
		label = src.ID
	}
	var rows []Credential
	add := func(kind, key, field, raw string) {
		c := Credential{
			ID: "mcp:" + src.ID + ":" + kind + ":" + field, Group: "mcp", Key: key, Label: label, Field: field, Ref: src.ID,
			Storage: "config.json · mcp source " + src.ID + " · " + kind + " " + field, Status: status(raw),
		}
		if envRef.MatchString(strings.TrimSpace(raw)) {
			c.Hint = strings.TrimSpace(raw)
		} else if raw != "" {
			c.Hint, c.Revealable = hint(raw), true
		}
		rows = append(rows, c)
	}
	for _, name := range sortedKeys(src.Headers) {
		if secretName(name) {
			add("header", "mcp_header", name, src.Headers[name])
		}
	}
	for _, name := range sortedKeys(src.Env) {
		if secretName(name) {
			add("env", "mcp_env", name, src.Env[name])
		}
	}
	if src.OAuthConfig != nil && src.OAuthConfig.ClientSecret != "" {
		add("oauth", "mcp_oauth_secret", "client_secret", src.OAuthConfig.ClientSecret)
	}
	return rows
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// botSecretFields is the platform form's secret fields; a platform with no
// form (Weixin's QR login) keeps its session in "token".
func botSecretFields(platform string) (fields []string, revealable bool) {
	cfg, ok := imbot.GetPlatformConfig(platform)
	if ok && len(cfg.Fields) > 0 {
		for _, f := range cfg.Fields {
			if f.Secret {
				fields = append(fields, f.Key)
			}
		}
		return fields, true
	}
	return []string{"token"}, false
}

func (h *Handler) botRows() []Credential {
	store := h.deps.BotSettings
	if store == nil {
		return nil
	}
	bots, err := store.ListSettings()
	if err != nil {
		return nil
	}
	var rows []Credential
	for _, b := range bots {
		fields, revealable := botSecretFields(b.Platform)
		for _, f := range fields {
			raw := botValue(b, f)
			c := Credential{
				ID: "bot:" + b.UUID + ":" + f, Group: "bot", Key: "bot_secret", Label: b.Name, Field: f,
				Ref: b.UUID, Platform: b.Platform, Storage: "tingly.db · imbot_settings.auth_config." + f,
				Status: status(raw), Revealable: revealable && raw != "",
			}
			if revealable {
				c.Hint = hint(raw)
			}
			rows = append(rows, c)
		}
	}
	return rows
}

func botValue(b db.Settings, field string) string {
	if v := b.Auth[field]; v != "" {
		return v
	}
	if field == "token" {
		return b.Token // legacy column
	}
	return ""
}

// --- Reveal and rotate ------------------------------------------------------

func (h *Handler) reveal(id string) (string, error) {
	kind, rest, _ := strings.Cut(id, ":")
	switch kind {
	case "system":
		cfg := h.deps.Config
		if cfg == nil {
			return "", errUnavailable
		}
		var v string
		switch rest {
		case "user_token":
			v = cfg.GetUserToken()
		case "model_token":
			v = cfg.GetModelToken()
		case "mcp_token":
			v = cfg.GetMCPToken()
		default:
			return "", errNotFound
		}
		if v == "" {
			return "", errNotFound
		}
		return v, nil
	case "sharing":
		r, err := h.sharingRecord(rest)
		if err != nil {
			return "", err
		}
		if r.RevokedAt != nil {
			return "", errNotRevealable
		}
		return r.TokenID, nil
	case "webtool", "mcp", "bot":
		row, ok := h.toolRow(id)
		if !ok {
			return "", errNotFound
		}
		if !row.Revealable {
			return "", errNotRevealable
		}
		return h.toolValue(row)
	}
	if h.exists(id) {
		return "", errNotRevealable
	}
	return "", errNotFound
}

func (h *Handler) toolRow(id string) (Credential, bool) {
	for _, row := range h.secretToolRows() {
		if row.ID == id {
			return row, true
		}
	}
	return Credential{}, false
}

// exists reports whether id names a listed row, without running the gh check.
func (h *Handler) exists(id string) bool {
	if id == "github" {
		return h.deps.GitHubSignedIn != nil
	}
	for _, row := range append(h.systemRows(), h.secretToolRows()...) {
		if row.ID == id {
			return true
		}
	}
	return false
}

// toolValue reads the stored value behind a listed tool row. It goes by the
// row's fields, not by re-parsing its id, so a ':' in a source id is harmless.
func (h *Handler) toolValue(row Credential) (string, error) {
	switch row.Group {
	case "webtool", "mcp":
		for _, src := range h.mcpSources() {
			if src.ID != row.Ref {
				continue
			}
			switch row.Key {
			case "webtool_key", "mcp_env":
				return src.Env[row.Field], nil
			case "mcp_header":
				return src.Headers[row.Field], nil
			case "mcp_oauth_secret":
				if src.OAuthConfig != nil {
					return src.OAuthConfig.ClientSecret, nil
				}
			}
		}
	case "bot":
		if h.deps.BotSettings == nil {
			return "", errUnavailable
		}
		b, err := h.deps.BotSettings.GetSettingsByUUID(row.Ref)
		if err != nil {
			return "", err
		}
		return botValue(b, row.Field), nil
	}
	return "", errNotFound
}

func (h *Handler) sharingRecord(rawID string) (*db.APITokenRecord, error) {
	store := h.deps.APITokens
	if store == nil {
		return nil, errUnavailable
	}
	id, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil {
		return nil, errNotFound
	}
	var rec db.APITokenRecord
	if err := store.GetDB().First(&rec, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errNotFound
		}
		return nil, err
	}
	return &rec, nil
}

func (h *Handler) rotate(id string) (string, error) {
	kind, rest, _ := strings.Cut(id, ":")
	switch kind {
	case "system":
		cfg := h.deps.Config
		if cfg == nil {
			return "", errUnavailable
		}
		var (
			gen func() (string, error)
			set func(string) error
		)
		switch rest {
		case "user_token":
			gen, set = config.GenerateUserToken, cfg.SetUserToken
		case "model_token":
			gen, set = config.GenerateModelToken, cfg.SetModelToken
		case "mcp_token":
			gen, set = config.GenerateMCPToken, cfg.SetMCPToken
		default:
			return "", errNotFound
		}
		v, err := gen()
		if err != nil {
			return "", fmt.Errorf("generate token: %w", err)
		}
		if err := set(v); err != nil {
			return "", fmt.Errorf("save token: %w", err)
		}
		return v, nil
	case "sharing":
		r, err := h.sharingRecord(rest)
		if err != nil {
			return "", err
		}
		if r.RevokedAt != nil {
			return "", errNotRotatable
		}
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		v := "tb-share-" + hex.EncodeToString(b)
		if err := h.deps.APITokens.UpdateTokenString(r.TokenID, v); err != nil {
			return "", err
		}
		return v, nil
	}
	if h.exists(id) {
		return "", errNotRotatable
	}
	return "", errNotFound
}
