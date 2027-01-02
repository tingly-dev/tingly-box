package db

// Moved here from non-test code: only tests use it.

// EventRole is the role a conversation event plays in the coordinator's
// history (what a project message's role used to say).
func EventRole(kind string) string {
	switch kind {
	case EvUser:
		return RoleUser
	case EvThreadUpdate:
		return RoleSystem
	}
	return RoleAssistant
}
