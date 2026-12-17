package diff

import (
	"testing"

	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestDiffParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	require.Error(t, (&Diff{}).Parse(ctx, []string{"-no-such-flag", "a", "b"}))
}
