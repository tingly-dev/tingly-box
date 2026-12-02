package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func setupTestAPITokenStore(t *testing.T) (*APITokenStore, string) {
	t.Helper()

	tmpDir := t.TempDir()

	store, err := NewAPITokenStore(tmpDir)
	if err != nil {
		t.Fatalf("Failed to create API token store: %v", err)
	}

	return store, tmpDir
}

func TestAPITokenStore_GetToken_NotFound(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	_, err := store.GetToken("non-existent-token")
	assert.Error(t, err)
}

func TestAPITokenStore_RevokeToken_NotFound(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	err := store.RevokeToken("non-existent", "reason")
	assert.Error(t, err)
}

func TestAPITokenStore_UpdateLastUsed_FirstCallPersists(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	_, err := store.CreateTokenWithTokenID("user-1", "token-1", "display", "admin", nil)
	assert.NoError(t, err)

	assert.NoError(t, store.UpdateLastUsed("token-1"))

	cached, err := store.GetToken("token-1")
	assert.NoError(t, err)
	assert.NotNil(t, cached.LastUsedAt)

	// Confirm it was actually persisted to SQLite, not just cached.
	var dbRecord APITokenRecord
	assert.NoError(t, store.db.Where("token_id = ?", "token-1").First(&dbRecord).Error)
	assert.NotNil(t, dbRecord.LastUsedAt)
}

func TestAPITokenStore_UpdateLastUsed_DebouncesWithinWindow(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	_, err := store.CreateTokenWithTokenID("user-1", "token-1", "display", "admin", nil)
	assert.NoError(t, err)

	assert.NoError(t, store.UpdateLastUsed("token-1"))
	first, err := store.GetToken("token-1")
	assert.NoError(t, err)

	// A second call inside the debounce window must not move last_used_at.
	assert.NoError(t, store.UpdateLastUsed("token-1"))
	second, err := store.GetToken("token-1")
	assert.NoError(t, err)

	assert.True(t, first.LastUsedAt.Equal(*second.LastUsedAt))
}

func TestAPITokenStore_UpdateLastUsed_WritesAgainAfterWindow(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	_, err := store.CreateTokenWithTokenID("user-1", "token-1", "display", "admin", nil)
	assert.NoError(t, err)
	assert.NoError(t, store.UpdateLastUsed("token-1"))

	// Simulate the debounce window having elapsed without sleeping in the test.
	store.mu.Lock()
	stale := time.Now().Add(-2 * defaultLastUsedDebounce)
	store.cache["token-1"].LastUsedAt = &stale
	store.mu.Unlock()

	assert.NoError(t, store.UpdateLastUsed("token-1"))
	refreshed, err := store.GetToken("token-1")
	assert.NoError(t, err)
	assert.True(t, refreshed.LastUsedAt.After(stale))
}

func TestAPITokenStore_PermissionGrantRevoke(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	if _, err := store.CreateTokenWithTokenID("user-1", "token-1", "display", "admin", nil); err != nil {
		t.Fatal(err)
	}

	// Existing keys hold no permissions: default deny.
	if granted, err := store.HasPermission("token-1", AccountPermissionFetchQuota); err != nil || granted {
		t.Fatalf("new key fetch_quota = %v, %v", granted, err)
	}

	updated, err := store.SetPermission("token-1", AccountPermissionFetchQuota, true)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if !updated.HasPermission(AccountPermissionFetchQuota) {
		t.Fatalf("grant did not return the permission: %#v", updated.Permissions)
	}
	if granted, _ := store.HasPermission("token-1", AccountPermissionFetchQuota); !granted {
		t.Fatal("permission not visible after grant")
	}

	// Granting twice is idempotent.
	if _, err := store.SetPermission("token-1", AccountPermissionFetchQuota, true); err != nil {
		t.Fatalf("re-grant: %v", err)
	}
	if current, _ := store.GetToken("token-1"); len(current.Permissions) != 1 {
		t.Fatalf("re-grant duplicated the key: %#v", current.Permissions)
	}

	if _, err := store.SetPermission("token-1", AccountPermissionFetchQuota, false); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if granted, _ := store.HasPermission("token-1", AccountPermissionFetchQuota); granted {
		t.Fatal("permission still granted after revoke")
	}
}

func TestAPITokenStore_PermissionsArePerAccount(t *testing.T) {
	store, _ := setupTestAPITokenStore(t)
	defer store.Close()

	for _, id := range []string{"token-a", "token-b"} {
		if _, err := store.CreateTokenForTeam(id+"-user", id, DefaultTeamID, "display", "admin", nil); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := store.SetPermission("token-a", AccountPermissionFetchQuota, true); err != nil {
		t.Fatal(err)
	}

	a, err := store.HasPermission("token-a", AccountPermissionFetchQuota)
	if err != nil || !a {
		t.Fatalf("granted account = %v, %v", a, err)
	}
	b, err := store.HasPermission("token-b", AccountPermissionFetchQuota)
	if err != nil {
		t.Fatal(err)
	}
	if b {
		t.Fatal("permission leaked to another account on the same team")
	}

	// Moving the key does not move the permission with someone else.
	if err := store.MoveTokenToTeam("token-b", DefaultTeamID); err != nil {
		t.Fatal(err)
	}
	if b, _ := store.HasPermission("token-b", AccountPermissionFetchQuota); b {
		t.Fatal("permission appeared after moving the key")
	}
}

func TestAPITokenStore_PermissionsRejectUnknownAndPreserveFutureKeys(t *testing.T) {
	dir := t.TempDir()
	store, err := NewAPITokenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateTokenWithTokenID("user-1", "token-1", "display", "admin", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPermission("token-1", AccountPermission("future_permission"), true); err == nil {
		t.Fatal("unknown permission was accepted")
	}

	// Simulate a value written by a newer version, then restart.
	if err := store.db.Exec(`UPDATE api_tokens SET permissions = ? WHERE token_id = ?`,
		`["future_permission"]`, "token-1").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewAPITokenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	future := AccountPermission("future_permission")
	if granted, _ := store.HasPermission("token-1", future); !granted {
		t.Fatal("future key was lost on load")
	}
	if _, err := store.SetPermission("token-1", AccountPermissionFetchQuota, true); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewAPITokenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.GetToken("token-1")
	if err != nil {
		t.Fatal(err)
	}
	if !current.HasPermission(future) {
		t.Fatalf("future key dropped on write: %#v", current.Permissions)
	}
	if !current.HasPermission(AccountPermissionFetchQuota) {
		t.Fatalf("granted permission missing: %#v", current.Permissions)
	}
	if len(current.Permissions) != 2 {
		t.Fatalf("permissions = %#v, want both keys", current.Permissions)
	}
}
