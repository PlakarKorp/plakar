package server

import (
	"bytes"
	"testing"

	"github.com/PlakarKorp/plakar/subcommands"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestServerParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	err := (&Server{}).Parse(ctx, []string{"--no-such-flag"})
	var usage subcommands.ErrUsage
	require.ErrorAs(t, err, &usage)
}
