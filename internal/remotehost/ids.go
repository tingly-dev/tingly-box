package remotehost

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

// IDSep joins a host id and a remote id into one Projects id
// (.design/remote-hosts.md D14): `<host>~<id>`. Projects ids are UUIDs and
// host ids are checked by ValidHostID, so neither contains it; it is URL-safe
// (RFC 3986 unreserved) and passes the router untouched.
const IDSep = "~"

var hostIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidHostID reports whether id can stand before IDSep.
func ValidHostID(id string) bool { return hostIDPattern.MatchString(id) }

// RemoteID is the id the UI sees for a remote host's entity.
func RemoteID(host, id string) string { return host + IDSep + id }

// SplitID splits a remote id into its host and the host's own id.
func SplitID(s string) (host, id string, ok bool) {
	i := strings.Index(s, IDSep)
	if i <= 0 || i == len(s)-1 || !ValidHostID(s[:i]) {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// keepIDFields are id-named fields that are not Projects entities on the
// remote: they mean the same on any machine (a Claude Code session, an IM
// chat, a background task) or travel only inside a thread already addressed
// by a remote id. They are never prefixed. idfields_test.go checks that every
// id-named field of the Projects API is either rewritten or listed here.
var keepIDFields = map[string]bool{
	"session_id":      true, // Claude Code's session (resume command, local sessions)
	"chat_id":         true, // IM, this box's
	"source_chat_id":  true,
	"bot_uuid":        true,
	"task_id":         true, // a background task, addressed under its thread
	"request_id":      true, // an approval, answered under its thread
	"input_id":        true, // a coordinator input, under its project
	"tool_use_id":     true,
	"conversation_id": true, // Chats are this box's (not proxied)
}

// RewritesField reports whether a JSON field holds an entity id to prefix.
func RewritesField(key string) bool {
	if keepIDFields[key] {
		return false
	}
	return key == "id" || strings.HasSuffix(key, "_id")
}

// PrefixIDs returns body with every entity id of host's answer prefixed with
// the host: `id` and `*_id` fields (not keepIDFields), a thread named as an
// event's source (`source_ref` when `source` is "thread"), and the same inside
// JSON carried as a string (an event's `payload`). Anything that is not JSON
// comes back as it is.
func PrefixIDs(host string, body []byte) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return body
	}
	out, err := json.Marshal(prefixValue(host, v))
	if err != nil {
		return body
	}
	return out
}

func prefixValue(host string, v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			switch {
			case RewritesField(k):
				t[k] = prefixID(host, child)
			case k == "source_ref" && t["source"] == "thread":
				t[k] = prefixID(host, child)
			case k == "payload":
				if s, ok := child.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") {
					t[k] = string(PrefixIDs(host, []byte(s)))
				} else {
					t[k] = prefixValue(host, child)
				}
			default:
				t[k] = prefixValue(host, child)
			}
		}
		return t
	case []any:
		for i, child := range t {
			t[i] = prefixValue(host, child)
		}
		return t
	}
	return v
}

func prefixID(host string, v any) any {
	switch t := v.(type) {
	case string:
		if t == "" || strings.Contains(t, IDSep) {
			return t
		}
		return RemoteID(host, t)
	case []any:
		for i, child := range t {
			t[i] = prefixID(host, child)
		}
		return t
	}
	return prefixValue(host, v)
}

// StripHost turns a value the page sends back into the host's own: a whole
// `<host>~<id>` becomes `<id>`. Anything else (another host's id, free text
// that happens to hold a "~", a path) is left as it is; only a path segment
// naming another host is refused, by the gateway.
func StripHost(host, s string) string {
	if rest, ok := strings.CutPrefix(s, host+IDSep); ok && idBody.MatchString(rest) {
		return rest
	}
	return s
}

// idBody is what follows the separator: an id, never text.
var idBody = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// StripJSON strips host's prefix from every string value of a JSON body
// (StripHost); a body that is not JSON comes back as it is.
func StripJSON(host string, body []byte) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return body
	}
	out, err := json.Marshal(stripValue(host, v))
	if err != nil {
		return body
	}
	return out
}

func stripValue(host string, v any) any {
	switch t := v.(type) {
	case string:
		return StripHost(host, t)
	case map[string]any:
		for k, child := range t {
			t[k] = stripValue(host, child)
		}
	case []any:
		for i, child := range t {
			t[i] = stripValue(host, child)
		}
	}
	return v
}

// PrefixFields returns body with the values of the named fields prefixed with
// the host, at any depth; nothing else changes. It is the Team API's rule
// (.design/team-remote-hosts.md G2): only Team ids carry the host, because
// every route naming a rule, key or provider also names its Team.
func PrefixFields(host string, body []byte, fields map[string]bool) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return body
	}
	var walk func(any) any
	walk = func(v any) any {
		switch t := v.(type) {
		case map[string]any:
			for k, child := range t {
				if fields[k] {
					if s, ok := child.(string); ok && s != "" && !strings.Contains(s, IDSep) {
						t[k] = RemoteID(host, s)
						continue
					}
				}
				t[k] = walk(child)
			}
		case []any:
			for i, child := range t {
				t[i] = walk(child)
			}
		}
		return v
	}
	out, err := json.Marshal(walk(v))
	if err != nil {
		return body
	}
	return out
}

// DropFields returns body without the named fields, at any depth. The Team
// gateway drops `token_id` from a remote host's answers: an older host still
// lists its keys' strings there (.design/team.md §14).
func DropFields(body []byte, fields map[string]bool) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return body
	}
	dropped := false
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, child := range t {
				if fields[k] {
					delete(t, k)
					dropped = true
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range t {
				walk(child)
			}
		}
	}
	walk(v)
	if !dropped {
		return body
	}
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}
