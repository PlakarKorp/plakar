package config

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	fsexporter "github.com/PlakarKorp/integrations/fs/exporter"
	fsimporter "github.com/PlakarKorp/integrations/fs/importer"
	bfs "github.com/PlakarKorp/integrations/fs/storage"
	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/connectors/exporter"
	"github.com/PlakarKorp/kloset/connectors/importer"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"
)

var errPingRefused = errors.New("ping refused by test backend")

// The "cfgpingfail" scheme opens like fs but refuses Ping, so ping can be
// exercised against a backend that is configured but unreachable.
type pingFailStore struct{ storage.Store }

func (pingFailStore) Ping(context.Context) error { return errPingRefused }

type pingFailImporter struct{ importer.Importer }

func (pingFailImporter) Ping(context.Context) error { return errPingRefused }

type pingFailExporter struct{ exporter.Exporter }

func (pingFailExporter) Ping(context.Context) error { return errPingRefused }

func toFS(config map[string]string) map[string]string {
	c := maps.Clone(config)
	c["location"] = "fs://" + strings.TrimPrefix(config["location"], "cfgpingfail://")
	return c
}

func init() {
	storage.Register("cfgpingfail", 0, func(ctx context.Context, proto string, config map[string]string) (storage.Store, error) {
		st, err := bfs.NewStore(ctx, "fs", toFS(config))
		if err != nil {
			return nil, err
		}
		return pingFailStore{st}, nil
	})
	importer.Register("cfgpingfail", 0, func(ctx context.Context, opts *connectors.Options, name string, config map[string]string) (importer.Importer, error) {
		imp, err := fsimporter.NewFSImporter(ctx, opts, "fs", toFS(config))
		if err != nil {
			return nil, err
		}
		return pingFailImporter{imp}, nil
	})
	exporter.Register("cfgpingfail", 0, func(ctx context.Context, opts *connectors.Options, name string, config map[string]string) (exporter.Exporter, error) {
		exp, err := fsexporter.NewFSExporter(ctx, opts, "fs", toFS(config))
		if err != nil {
			return nil, err
		}
		return pingFailExporter{exp}, nil
	})
}

// TestPingReportsBackendFailure checks that ping surfaces the backend's Ping
// error instead of claiming the configuration is fine.
func TestPingReportsBackendFailure(t *testing.T) {
	for _, kind := range []string{"store", "source", "destination"} {
		t.Run(kind, func(t *testing.T) {
			ctx, bufOut, _ := newCtx(t)
			require.NoError(t, dispatchSubcommand(ctx, kind, "add", []string{"x", "cfgpingfail://" + t.TempDir()}))

			err := dispatchSubcommand(ctx, kind, "ping", []string{"x"})
			require.ErrorIs(t, err, errPingRefused)
			require.NotContains(t, bufOut.String(), "configuration OK")
		})
	}
}

// TestPingWritesToContextStdout checks that a successful ping reports on
// ctx.Stdout.
func TestPingWritesToContextStdout(t *testing.T) {
	for _, kind := range []string{"store", "source", "destination"} {
		t.Run(kind, func(t *testing.T) {
			ctx, bufOut, _ := newCtx(t)
			require.NoError(t, dispatchSubcommand(ctx, kind, "add", []string{"x", fsLoc(t)}))
			require.NoError(t, dispatchSubcommand(ctx, kind, "ping", []string{"x"}))
			require.Contains(t, bufOut.String(), "configuration OK")
		})
	}
}

func TestImportMissingConfigFile(t *testing.T) {
	ctx, _, _ := newCtx(t)

	err := dispatchSubcommand(ctx, "store", "import", []string{"-config", "/nonexistent/plakar-import.yaml"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to open file")
	require.Empty(t, ctx.Config.Repositories)
}

// TestImportStorePassphraseCmdWarns checks the warning the man page promises
// when an imported store carries a passphrase_cmd, and that the store is
// still imported.
func TestImportStorePassphraseCmdWarns(t *testing.T) {
	ctx, _, bufErr := newCtx(t)
	conf := writeConf(t, "stores.yaml", "vault:\n  location: fs:///v\n  passphrase_cmd: echo secret\n")

	require.NoError(t, dispatchSubcommand(ctx, "store", "import", []string{"-config", conf}))
	require.Equal(t, "echo secret", ctx.Config.Repositories["vault"]["passphrase_cmd"])
	require.Contains(t, bufErr.String(), `store "vault" has a passphrase_cmd`)
	require.Contains(t, bufErr.String(), "make sure you trust this configuration")
}

// TestImportSourcePassphraseCmdNoWarning checks that the passphrase_cmd
// warning is specific to stores, where it is executed on unlock.
func TestImportSourcePassphraseCmdNoWarning(t *testing.T) {
	ctx, _, bufErr := newCtx(t)
	conf := writeConf(t, "sources.yaml", "src:\n  location: fs:///v\n  passphrase_cmd: echo secret\n")

	require.NoError(t, dispatchSubcommand(ctx, "source", "import", []string{"-config", conf}))
	require.True(t, ctx.Config.HasSource("src"))
	require.NotContains(t, bufErr.String(), "passphrase_cmd")
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestShowEncodeFailure(t *testing.T) {
	for _, format := range []string{"-json", "-ini", "-yaml"} {
		t.Run(format, func(t *testing.T) {
			ctx, _, _ := newCtx(t, withStore("r", "fs:///r"))
			ctx.Stdout = failingWriter{}

			err := dispatchSubcommand(ctx, "store", "show", []string{format, "r"})
			require.Error(t, err)
			require.Contains(t, err.Error(), `failed to encode store "r"`)
		})
	}
}

// TestEntityParseFlagErrors checks that help and unknown options are rejected
// at Parse time for every entity command.
func TestEntityParseFlagErrors(t *testing.T) {
	cmds := map[string]func() subcommands.Subcommand{
		"store":       func() subcommands.Subcommand { return &ConfigStoreCmd{} },
		"source":      func() subcommands.Subcommand { return &ConfigSourceCmd{} },
		"destination": func() subcommands.Subcommand { return &ConfigDestinationCmd{} },
		"policy":      func() subcommands.Subcommand { return &ConfigPolicyCmd{} },
	}
	for name, newCmd := range cmds {
		t.Run(name+"/help", func(t *testing.T) {
			ctx, _, _ := newCtx(t)
			require.ErrorIs(t, newCmd().Parse(ctx, []string{"-h"}), pflag.ErrHelp)
		})
		t.Run(name+"/unknown-flag", func(t *testing.T) {
			ctx, _, _ := newCtx(t)
			err := newCmd().Parse(ctx, []string{"--no-such-flag", "show"})
			var usage subcommands.ErrUsage
			require.ErrorAs(t, err, &usage)
		})
	}
}

func TestImportEmptyConfig(t *testing.T) {
	ctx, _, _ := newCtx(t, withStore("keep", "fs:///keep"))
	conf := writeConf(t, "empty.yaml", "")

	err := dispatchSubcommand(ctx, "store", "import", []string{"-config", conf})
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to load config")
	require.Len(t, ctx.Config.Repositories, 1)
}

func TestSetMissingKeyValue(t *testing.T) {
	ctx, _, _ := newCtx(t, withStore("r", "fs:///r"))

	err := dispatchSubcommand(ctx, "store", "set", []string{"r"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "Usage: plakar store set")
	require.Equal(t, map[string]string{"location": "fs:///r"}, ctx.Config.Repositories["r"])
}
