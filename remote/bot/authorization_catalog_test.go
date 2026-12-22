package bot

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// What a denied chat is told names the permission it lacks, from the catalog.
func TestDeniedActionTextComesFromCatalog(t *testing.T) {
	require.Equal(t,
		msgcat.Text(msgcat.KeyAccessDeniedPrivileged),
		DeniedActionText(access.ActionRemoteControlPrivileged))
	require.Equal(t,
		msgcat.Text(msgcat.KeyAccessDeniedApprove),
		DeniedActionText(access.ActionRemoteControlApprove))
}
