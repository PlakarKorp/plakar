package appcontext

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/kcontext"
	"github.com/PlakarKorp/pkg"
	"github.com/PlakarKorp/pkg/signify"
	"github.com/PlakarKorp/plakar/config"
	"github.com/PlakarKorp/plakar/cookies"
)

type AppContext struct {
	*kcontext.KContext

	cookies     *cookies.Manager  `msgpack:"-"`
	pkgmgr      *pkg.Manager      `msgpack:"-"`
	pkgverifier *signify.Verifier `msgpack:"-"`
	pkgunsigned atomic.Bool       `msgpack:"-"`
	Config      *config.Config    `msgpack:"-"`

	ConfigDir string
	secret    []byte

	StoreConfig map[string]string

	Quiet  bool
	Silent bool

	// ProgressSummary is set when the selected renderer consumes fs.summary,
	// which costs backup an extra scan of the source.
	ProgressSummary bool
}

func NewAppContext() *AppContext {
	return &AppContext{
		KContext: kcontext.NewKContext(),
	}
}

func NewAppContextFrom(ctx *AppContext) *AppContext {
	return &AppContext{
		KContext: kcontext.NewKContextFrom(ctx.GetInner()),

		cookies:     ctx.cookies,
		pkgmgr:      ctx.pkgmgr,
		pkgverifier: ctx.pkgverifier,
		ConfigDir:   ctx.ConfigDir,
	}
}

// XXX: This needs to go away progressively by migrating to AppContext.
func (c *AppContext) GetInner() *kcontext.KContext {
	return c.KContext
}

func (c *AppContext) ErrorCause(err error) error {
	if errors.Is(err, context.Canceled) {
		if cause := context.Cause(c.Context); cause != nil {
			return cause
		}
	}
	return err
}

func (c *AppContext) SetSecret(secret []byte) {
	c.secret = secret
}

func (c *AppContext) GetSecret() []byte {
	return c.secret
}

func (ctx *AppContext) ImporterOpts() *connectors.Options {
	return &connectors.Options{
		Hostname:        ctx.Hostname,
		OperatingSystem: ctx.OperatingSystem,
		Architecture:    ctx.Architecture,
		CWD:             ctx.CWD,
		MaxConcurrency:  ctx.MaxConcurrency,
		Stdin:           ctx.Stdin,
		Stdout:          ctx.Stdout,
		Stderr:          ctx.Stderr,
	}
}

func (ctx *AppContext) ExporterOpts() *connectors.Options {
	return &connectors.Options{
		Hostname:        ctx.Hostname,
		OperatingSystem: ctx.OperatingSystem,
		Architecture:    ctx.Architecture,
		CWD:             ctx.CWD,
		MaxConcurrency:  ctx.MaxConcurrency,
		Stdin:           ctx.Stdin,
		Stdout:          ctx.Stdout,
		Stderr:          ctx.Stderr,
	}
}

func (c *AppContext) SetCookies(cacheManager *cookies.Manager) {
	c.cookies = cacheManager
}

func (c *AppContext) GetCookies() *cookies.Manager {
	return c.cookies
}

func (c *AppContext) SetPkgManager(pluginsManager *pkg.Manager) {
	c.pkgmgr = pluginsManager
}

func (c *AppContext) GetPkgManager() *pkg.Manager {
	return c.pkgmgr
}

func (c *AppContext) SetPkgVerifier(verifier *signify.Verifier) {
	c.pkgverifier = verifier
}

func (c *AppContext) GetPkgVerifier() *signify.Verifier {
	return c.pkgverifier
}

// SetPkgAllowUnsigned lets the package manager install artifacts that carry
// no signature. Signed ones are still verified.
func (c *AppContext) SetPkgAllowUnsigned(allow bool) {
	c.pkgunsigned.Store(allow)
}

func (c *AppContext) PkgAllowUnsigned() bool {
	return c.pkgunsigned.Load()
}

func (c *AppContext) ReloadConfig() error {
	cfg, err := config.Load(c.ConfigDir)
	if err != nil {
		return err
	}
	c.Config = cfg
	return nil
}
