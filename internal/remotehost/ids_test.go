package remotehost

import (
	"strings"
	"testing"
)

func TestDropFields(t *testing.T) {
	in := []byte(`{"tokens":[{"token_id":"tb-share-secret","key_id":"7","team_id":"t1"}],"total":1}`)
	out := string(DropFields(in, map[string]bool{"token_id": true}))
	if strings.Contains(out, "tb-share-secret") || !strings.Contains(out, `"key_id":"7"`) || !strings.Contains(out, `"total":1`) {
		t.Fatalf("DropFields = %s", out)
	}
	same := []byte(`{"key_id":"7"}`)
	if got := DropFields(same, map[string]bool{"token_id": true}); string(got) != string(same) {
		t.Fatalf("an answer without the field changed: %s", got)
	}
}
