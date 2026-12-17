package subcommands

import (
	"errors"
	goflag "flag"
	"testing"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"
)

// optCmd declares a string option with a shorthand and a go flag.Value
// option, the two shapes ParseCobra has to cope with besides plain ones.
type optCmd struct {
	SubcommandBase
	name string
	val  *stringValue
}

type stringValue struct{ s string }

func (v *stringValue) String() string     { return v.s }
func (v *stringValue) Set(s string) error { v.s = s; return nil }

func (c *optCmd) CobraCommand() *cobra.Command {
	cc := &cobra.Command{Use: "opt"}
	cc.Flags().StringVarP(&c.name, "name", "n", "", "")
	cc.Flags().Bool("verbose", false, "")
	cc.Flags().Var(GoValue(c.val), "go", "")
	return cc
}
func (c *optCmd) Parse(*appcontext.AppContext, []string) error { return nil }
func (c *optCmd) Execute(*appcontext.AppContext, *repository.Repository) (int, error) {
	return 0, nil
}

func newOptCmd() *optCmd { return &optCmd{val: &stringValue{}} }

func TestParseCobraOptions(t *testing.T) {
	c := newOptCmd()
	rest, err := ParseCobra(c, []string{"-name", "snap", "-go", "v", "-verbose", "pos1", "-x"})
	require.NoError(t, err)
	require.Equal(t, "snap", c.name)
	require.Equal(t, "v", c.val.s)
	require.Equal(t, []string{"pos1", "-x"}, rest, "options stop at the first operand")
}

func TestParseCobraHelp(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"-verbose", "-help"}} {
		_, err := ParseCobra(newOptCmd(), args)
		require.ErrorIs(t, err, pflag.ErrHelp, "%v", args)
	}
}

func TestParseCobraUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown single-dash": {"-nope"},
		"unknown double-dash": {"--nope"},
		"missing value":       {"--name"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseCobra(newOptCmd(), args)
			var usage ErrUsage
			require.ErrorAs(t, err, &usage)
			require.NotEmpty(t, usage.Error())
			require.Equal(t, err.Error(), errors.Unwrap(usage).Error())
		})
	}
}

// A help option given as the value of a shorthand option is a value, not a
// request for help.
func TestHasHelpOptShorthandValue(t *testing.T) {
	flags := newOptCmd().CobraCommand().Flags()
	require.False(t, HasHelpOpt(flags, []string{"-n", "-h"}))
	require.True(t, HasHelpOpt(flags, []string{"-n", "x", "-h"}))
}

// SingleDash leaves a genuine shorthand and its value for pflag to resolve.
func TestSingleDashShorthand(t *testing.T) {
	flags := newOptCmd().CobraCommand().Flags()
	for _, tc := range []struct{ in, want []string }{
		{[]string{"-n=snap", "-verbose", "pos"}, []string{"-n=snap", "--verbose", "pos"}},
		{[]string{"-n", "snap", "-go", "v", "pos"}, []string{"-n", "snap", "--go", "v", "pos"}},
	} {
		out, err := SingleDash(flags, tc.in)
		require.NoError(t, err)
		require.Equal(t, tc.want, out, "%v", tc.in)
	}
}

func TestGoValueType(t *testing.T) {
	v := GoValue(&stringValue{})
	require.Equal(t, "value", v.Type())
	var _ goflag.Value = v
}

// Leaves of the tree are runnable so cobra completes them; running one is a
// no-op, the real dispatch happens elsewhere.
func TestTreeLeavesAreRunnable(t *testing.T) {
	withRegistry(t, []subcmd{reg("version", "version"), reg("diag snapshot", "diag", "snapshot")})
	root := &cobra.Command{Use: "plakar"}
	Tree(root)

	for _, path := range [][]string{{"version"}, {"diag", "snapshot"}} {
		c, _, err := root.Find(path)
		require.NoError(t, err)
		require.True(t, c.Runnable(), "%v", path)
		require.NoError(t, c.RunE(c, nil))
	}
	diag, _, err := root.Find([]string{"diag"})
	require.NoError(t, err)
	require.False(t, diag.Runnable(), "an unregistered parent is not a command")
}

func TestArgSpecTrailingSpace(t *testing.T) {
	require.Equal(t, "", argSpec("ls ", 1))
}
