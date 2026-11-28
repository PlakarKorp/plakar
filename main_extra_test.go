package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetPassphraseFromEnv_PassphraseCmd(t *testing.T) {
	ctx := newTestCtx(t)
	// passphrase_cmd runs a shell command whose stdout is the passphrase.
	params := map[string]string{"passphrase_cmd": "echo hunter2"}
	pass, err := getPassphraseFromEnv(ctx, params)
	require.NoError(t, err)
	require.Equal(t, "hunter2", pass)
	// the key is consumed from the params map
	_, ok := params["passphrase_cmd"]
	require.False(t, ok)
}
