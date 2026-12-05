package chat

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// The pairing prompts a user sees are the catalog's, so a wording change
// happens in one place and cannot drift between the hint and the errors.
func TestPairingMessagesComeFromCatalog(t *testing.T) {
	require.Equal(t, msgcat.Text(msgcat.KeyAccessPairingRequired), pairingHintMessage())
	require.Equal(t, msgcat.Text(msgcat.KeyAccessPairLocked), userFacingPairError(bot.ErrPairLocked))
	require.Equal(t, msgcat.Text(msgcat.KeyAccessPairExpired), userFacingPairError(bot.ErrPairCodeExpired))
	require.Equal(t, msgcat.Text(msgcat.KeyAccessPairMissing), userFacingPairError(bot.ErrPairCodeMissing))
	require.Equal(t, msgcat.Text(msgcat.KeyAccessPairMismatch), userFacingPairError(bot.ErrPairCodeMismatch))
	require.Equal(t, msgcat.Text(msgcat.KeyAccessPairFailed), userFacingPairError(errTestPairFailed{}))
}

type errTestPairFailed struct{}

func (errTestPairFailed) Error() string { return "internal detail" }
