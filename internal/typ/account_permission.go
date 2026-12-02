package typ

// AccountPermission names one capability granted to a sharing-key account
// (one api_tokens row). Keys are typed, product-defined strings and follow the
// remote bot action convention `<group>.<verb>` (e.g. "quota.read"), so the
// same vocabulary can grow without inventing a second dimension.
//
// This catalog is the source of truth: storage keeps the key strings,
// control-plane validation calls Valid(), and the frontend mirrors this list
// (frontend/src/constants/accountPermissions.ts).
type AccountPermission string

const (
	// PermissionQuotaRead lets the account read the quota relay
	// (GET /tingly/team[/v1]/quota), e.g. a downstream box pointed here.
	PermissionQuotaRead AccountPermission = "quota.read"
)

// AccountPermissionDescriptor describes one catalog entry for display and
// grouping. Label text lives in the frontend's i18n, not here.
type AccountPermissionDescriptor struct {
	Key   AccountPermission
	Group string
	Order int
}

var accountPermissionCatalog = []AccountPermissionDescriptor{
	{Key: PermissionQuotaRead, Group: "quota", Order: 10},
}

// AccountPermissionCatalog returns the known permissions in display order. The
// slice is a copy: callers cannot mutate the catalog.
func AccountPermissionCatalog() []AccountPermissionDescriptor {
	out := make([]AccountPermissionDescriptor, len(accountPermissionCatalog))
	copy(out, accountPermissionCatalog)
	return out
}

// Valid reports whether this version knows the permission. Stored values that
// are not known (written by a newer version) are still preserved; they are
// simply never granted or checked here.
func (p AccountPermission) Valid() bool {
	for _, descriptor := range accountPermissionCatalog {
		if descriptor.Key == p {
			return true
		}
	}
	return false
}
