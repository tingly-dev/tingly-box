package db

import "testing"

func TestTeamStore_EnsuresDefaultAndCRUD(t *testing.T) {
	store, err := NewTeamStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	defaultTeam, err := store.Get(DefaultTeamID)
	if err != nil {
		t.Fatalf("get default team: %v", err)
	}
	if defaultTeam.Slug != DefaultTeamSlug || defaultTeam.Name != DefaultTeamName || !defaultTeam.Enabled {
		t.Fatalf("unexpected default team: %#v", defaultTeam)
	}

	created, err := store.Create("Engineering")
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	if created.ID == "" || created.ID == DefaultTeamID {
		t.Fatalf("unexpected created ID: %q", created.ID)
	}
	if created.Slug != "t1" {
		t.Fatalf("created slug = %q, want t1", created.Slug)
	}

	updated, err := store.Update(created.ID, "Platform")
	if err != nil {
		t.Fatalf("update team: %v", err)
	}
	if updated.Name != "Platform" || updated.Slug != "t1" {
		t.Fatalf("unexpected update: %#v", updated)
	}

	if err := store.SetEnabled(created.ID, false); err != nil {
		t.Fatalf("disable team: %v", err)
	}
	disabled, _ := store.Get(created.ID)
	if disabled.Enabled {
		t.Fatal("team remained enabled")
	}
	if err := store.Delete(created.ID); err != nil {
		t.Fatalf("delete team: %v", err)
	}
	if _, err := store.Get(created.ID); err == nil {
		t.Fatal("deleted team still exists")
	}
	if err := store.Delete(DefaultTeamID); err == nil {
		t.Fatal("default team deletion should be rejected")
	}
}

func TestTeamStore_MigratesLegacyDefaultTeamName(t *testing.T) {
	for _, legacyName := range legacyDefaultTeamNames {
		t.Run(legacyName, func(t *testing.T) {
			dir := t.TempDir()
			store, err := NewTeamStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.db.Model(&TeamRecord{}).
				Where("id = ?", DefaultTeamID).
				Update("name", legacyName).Error; err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}

			reopened, err := NewTeamStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()

			defaultTeam, err := reopened.Get(DefaultTeamID)
			if err != nil {
				t.Fatal(err)
			}
			if defaultTeam.Name != DefaultTeamName {
				t.Fatalf("default team name = %q, want %q", defaultTeam.Name, DefaultTeamName)
			}
		})
	}
}

func TestTeamStore_GeneratesFirstAvailableSlugAndRejectsDuplicateNames(t *testing.T) {
	store, err := NewTeamStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	first, err := store.Create("One")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Create("Two")
	if err != nil {
		t.Fatal(err)
	}
	third, err := store.Create("Three")
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug != "t1" || second.Slug != "t2" || third.Slug != "t3" {
		t.Fatalf("generated slugs = %q, %q, %q", first.Slug, second.Slug, third.Slug)
	}
	if err := store.Delete(second.ID); err != nil {
		t.Fatal(err)
	}
	replacement, err := store.Create("Replacement")
	if err != nil {
		t.Fatal(err)
	}
	if replacement.Slug != "t2" {
		t.Fatalf("replacement slug = %q, want t2", replacement.Slug)
	}
	if _, err := store.Create("One"); err == nil {
		t.Fatal("duplicate team name should be rejected")
	}
}

func TestAPITokenStore_DefaultBindingMoveAndTeamDisable(t *testing.T) {
	dir := t.TempDir()
	manager, err := NewStoreManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	teams := manager.Team()
	tokens := manager.APIToken()
	record, err := tokens.CreateTokenWithTokenID("user", "tb-share-default", "default", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if record.TeamID != DefaultTeamID {
		t.Fatalf("default team ID = %q", record.TeamID)
	}

	other, err := teams.Create("Other")
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.MoveTokenToTeam(record.TokenID, other.ID); err != nil {
		t.Fatalf("move token: %v", err)
	}
	moved, err := tokens.ValidateToken(record.TokenID)
	if err != nil {
		t.Fatalf("validate moved token: %v", err)
	}
	if moved.TeamID != other.ID {
		t.Fatalf("moved team ID = %q, want %q", moved.TeamID, other.ID)
	}
	if err := teams.Delete(other.ID); err == nil {
		t.Fatal("team with sharing keys should not be deleted")
	}
	if err := teams.SetEnabled(other.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.ValidateToken(record.TokenID); err == nil {
		t.Fatal("token for disabled team should be rejected")
	}
}

func TestAPITokenStore_BackfillsEmptyTeamID(t *testing.T) {
	dir := t.TempDir()
	store, err := NewAPITokenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateTokenWithTokenID("user", "tb-share-legacy", "legacy", "admin", nil); err != nil {
		t.Fatal(err)
	}
	if err := store.db.Model(&APITokenRecord{}).Where("token_id = ?", "tb-share-legacy").Update("team_id", "").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := NewAPITokenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	record, err := reopened.ValidateToken("tb-share-legacy")
	if err != nil {
		t.Fatalf("validate backfilled token: %v", err)
	}
	if record.TeamID != DefaultTeamID {
		t.Fatalf("backfilled team ID = %q", record.TeamID)
	}
}

func TestTeamStore_PermissionGrantRevoke(t *testing.T) {
	store, err := NewTeamStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	team, err := store.Create("Research")
	if err != nil {
		t.Fatal(err)
	}

	// An account created before permissions existed holds none: default deny.
	granted, err := store.HasPermission(team.ID, TeamPermissionFetchQuota)
	if err != nil {
		t.Fatal(err)
	}
	if granted {
		t.Fatal("new team already has fetch_quota")
	}

	updated, err := store.SetPermission(team.ID, TeamPermissionFetchQuota, true)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if !updated.HasPermission(TeamPermissionFetchQuota) {
		t.Fatalf("grant did not return the permission: %#v", updated.Permissions)
	}
	if granted, _ = store.HasPermission(team.ID, TeamPermissionFetchQuota); !granted {
		t.Fatal("permission not visible after grant")
	}

	// Granting twice is idempotent.
	if _, err := store.SetPermission(team.ID, TeamPermissionFetchQuota, true); err != nil {
		t.Fatalf("re-grant: %v", err)
	}
	if current, _ := store.Get(team.ID); len(current.Permissions) != 1 {
		t.Fatalf("re-grant duplicated the key: %#v", current.Permissions)
	}

	if _, err := store.SetPermission(team.ID, TeamPermissionFetchQuota, false); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if granted, _ = store.HasPermission(team.ID, TeamPermissionFetchQuota); granted {
		t.Fatal("permission still granted after revoke")
	}
	// Revoking twice is idempotent.
	if _, err := store.SetPermission(team.ID, TeamPermissionFetchQuota, false); err != nil {
		t.Fatalf("re-revoke: %v", err)
	}
}

func TestTeamStore_PermissionsRejectUnknownAndPreserveFutureKeys(t *testing.T) {
	dir := t.TempDir()
	store, err := NewTeamStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := store.Create("Research")
	if err != nil {
		t.Fatal(err)
	}

	// A stale/newer client cannot grant a permission this version does not
	// know; that would silently widen access.
	if _, err := store.SetPermission(team.ID, TeamPermission("future_permission"), true); err == nil {
		t.Fatal("unknown permission was accepted")
	}

	// Simulate a key written by a newer version directly in the column, then
	// restart so it is loaded from storage.
	if err := store.db.Exec(`UPDATE teams SET permissions = ? WHERE id = ?`,
		`["future_permission"]`, team.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewTeamStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	future := TeamPermission("future_permission")
	if granted, _ := store.HasPermission(team.ID, future); !granted {
		t.Fatal("future key was lost on load")
	}

	// Granting today's permission must not rewrite the list and drop the key
	// this version does not understand.
	if _, err := store.SetPermission(team.ID, TeamPermissionFetchQuota, true); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewTeamStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.Get(team.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !current.HasPermission(future) {
		t.Fatalf("future key dropped on write: %#v", current.Permissions)
	}
	if !current.HasPermission(TeamPermissionFetchQuota) {
		t.Fatalf("granted permission missing: %#v", current.Permissions)
	}
	if len(current.Permissions) != 2 {
		t.Fatalf("permissions = %#v, want both keys", current.Permissions)
	}
}

func TestTeamStore_PermissionsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := NewTeamStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	team, err := store.Create("Research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPermission(team.ID, TeamPermissionFetchQuota, true); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewTeamStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if granted, err := store.HasPermission(team.ID, TeamPermissionFetchQuota); err != nil || !granted {
		t.Fatalf("permission after restart = %v, %v", granted, err)
	}
}
