package subcommands

import (
	"errors"
	"fmt"

	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/versioning"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/utils"
)

var (
	ErrRepoNotFound     = errors.New("failed to open the repository")
	ErrRepoIncompatible = errors.New("incompatible repository version")
	ErrCantUnlock       = errors.New("failed to unlock repository")
)

// ResolvePassphrase removes passphrase and passphrase_cmd from config and
// returns the passphrase they give, or "" if neither is set.  passphrase
// wins over passphrase_cmd.
func ResolvePassphrase(config map[string]string) (string, error) {
	pass, hasPass := config["passphrase"]
	cmd, hasCmd := config["passphrase_cmd"]
	delete(config, "passphrase")
	delete(config, "passphrase_cmd")

	if hasPass {
		return pass, nil
	}
	if hasCmd {
		return getPassphraseFromCommand(cmd)
	}
	return "", nil
}

// OpenOptions controls how OpenRepository unlocks an encrypted repository.
type OpenOptions struct {
	// Passphrase, if set, is tried once and never prompted for.
	Passphrase string

	// Prompt labels the passphrase prompt; empty means never prompt.
	Prompt string

	// Repository is passed to repository.NewRepository; nil means a
	// read-only state cache and no rebuild.
	Repository *repository.RepositoryOpts
}

// OpenRepository opens the store described by config, checks its version and
// plaintext consent, unlocks it and builds the repository.  The returned key
// is nil for a plaintext repository.  The caller closes both the repository
// and its Store().
func OpenRepository(ctx *appcontext.AppContext, config map[string]string, opts OpenOptions) (*repository.Repository, []byte, error) {
	store, serialized, err := storage.Open(ctx.GetInner(), config)
	if err != nil {
		return nil, nil, fmt.Errorf("%w at %s: %w", ErrRepoNotFound, config["location"], err)
	}

	repo, key, err := newRepository(ctx, store, serialized, config["location"], opts)
	if err != nil {
		// the open error is the one worth reporting
		_ = store.Close(ctx)
		return nil, nil, err
	}
	return repo, key, nil
}

func newRepository(ctx *appcontext.AppContext, store storage.Store, serialized []byte, location string, opts OpenOptions) (*repository.Repository, []byte, error) {
	config, err := storage.NewConfigurationFromWrappedBytes(serialized)
	if err != nil {
		return nil, nil, err
	}

	if config.Version != versioning.FromString(storage.VERSION) {
		return nil, nil, fmt.Errorf("%w: %s != %s", ErrRepoIncompatible,
			config.Version, storage.VERSION)
	}

	if err := utils.CheckPlaintext(location, config.Encryption != nil); err != nil {
		return nil, nil, err
	}

	key, err := unlock(config, opts)
	if err != nil {
		return nil, nil, err
	}

	repo, err := repository.NewRepository(ctx.GetInner(), key, store, serialized, opts.Repository)
	if err != nil {
		return nil, nil, err
	}
	return repo, key, nil
}

func unlock(config *storage.Configuration, opts OpenOptions) ([]byte, error) {
	if config.Encryption == nil {
		return nil, nil
	}

	if opts.Passphrase != "" {
		key, err := tryPassphrase(config, []byte(opts.Passphrase))
		if err == nil && key == nil {
			err = ErrCantUnlock
		}
		return key, err
	}

	if opts.Prompt == "" {
		return nil, ErrCantUnlock
	}

	for range 3 {
		secret, err := getPassphrase(opts.Prompt)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrCantUnlock, err)
		}

		key, err := tryPassphrase(config, secret)
		if err != nil || key != nil {
			return key, err
		}
	}

	return nil, ErrCantUnlock
}

// tryPassphrase returns a nil key and no error for a wrong passphrase.
func tryPassphrase(config *storage.Configuration, secret []byte) ([]byte, error) {
	key, err := encryption.DeriveKey(config.Encryption.KDFParams, secret)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCantUnlock, err)
	}
	if !encryption.VerifyCanary(config.Encryption, key) {
		return nil, nil
	}
	return key, nil
}
