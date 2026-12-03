package typ

import "testing"

func TestAccountPermissionCatalog(t *testing.T) {
	catalog := AccountPermissionCatalog()
	if len(catalog) == 0 {
		t.Fatal("catalog is empty")
	}
	lastOrder := 0
	for _, descriptor := range catalog {
		if !descriptor.Key.Valid() {
			t.Errorf("catalog key %q is not Valid()", descriptor.Key)
		}
		if descriptor.Group == "" {
			t.Errorf("catalog key %q has no group", descriptor.Key)
		}
		if descriptor.Order < lastOrder {
			t.Errorf("catalog order is not ascending at %q", descriptor.Key)
		}
		lastOrder = descriptor.Order
	}
	if !PermissionQuotaRead.Valid() {
		t.Fatal("quota.read is not a known permission")
	}
}

func TestAccountPermissionValidRejectsUnknown(t *testing.T) {
	for _, key := range []AccountPermission{"", "future.permission", "quota.write", "fetch_quota"} {
		if key.Valid() {
			t.Errorf("%q should not be valid", key)
		}
	}
}

func TestAccountPermissionCatalogReturnsCopy(t *testing.T) {
	first := AccountPermissionCatalog()
	first[0].Key = "mutated"
	if second := AccountPermissionCatalog(); second[0].Key == "mutated" {
		t.Fatal("catalog is shared mutable state")
	}
}
