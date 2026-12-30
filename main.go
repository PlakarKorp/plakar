package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/caching/pebble"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/logging"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/versioning"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/cookies"
	"github.com/PlakarKorp/plakar/exitcodes"
	"github.com/PlakarKorp/plakar/reporting"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/ui"
	jsonui "github.com/PlakarKorp/plakar/ui/json"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/PlakarKorp/plakar/ui/tui"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/denisbrodbeck/machineid"
	"github.com/google/uuid"
	"github.com/spf13/pflag"

	_ "github.com/PlakarKorp/plakar/subcommands/archive"
	_ "github.com/PlakarKorp/plakar/subcommands/backup"
	_ "github.com/PlakarKorp/plakar/subcommands/cached"
	_ "github.com/PlakarKorp/plakar/subcommands/cat"
	_ "github.com/PlakarKorp/plakar/subcommands/check"
	_ "github.com/PlakarKorp/plakar/subcommands/config"
	_ "github.com/PlakarKorp/plakar/subcommands/create"
	_ "github.com/PlakarKorp/plakar/subcommands/diag"
	_ "github.com/PlakarKorp/plakar/subcommands/diff"
	_ "github.com/PlakarKorp/plakar/subcommands/digest"
	_ "github.com/PlakarKorp/plakar/subcommands/dup"
	_ "github.com/PlakarKorp/plakar/subcommands/help"
	_ "github.com/PlakarKorp/plakar/subcommands/info"
	_ "github.com/PlakarKorp/plakar/subcommands/locate"
	_ "github.com/PlakarKorp/plakar/subcommands/login"
	_ "github.com/PlakarKorp/plakar/subcommands/ls"
	_ "github.com/PlakarKorp/plakar/subcommands/maintenance"
	_ "github.com/PlakarKorp/plakar/subcommands/mcp"
	_ "github.com/PlakarKorp/plakar/subcommands/mount"
	_ "github.com/PlakarKorp/plakar/subcommands/pkg"
	_ "github.com/PlakarKorp/plakar/subcommands/prune"
	_ "github.com/PlakarKorp/plakar/subcommands/ptar"
	_ "github.com/PlakarKorp/plakar/subcommands/repair"
	_ "github.com/PlakarKorp/plakar/subcommands/restore"
	_ "github.com/PlakarKorp/plakar/subcommands/rm"
	_ "github.com/PlakarKorp/plakar/subcommands/server"
	_ "github.com/PlakarKorp/plakar/subcommands/service"
	_ "github.com/PlakarKorp/plakar/subcommands/sync"
	_ "github.com/PlakarKorp/plakar/subcommands/ui"
	_ "github.com/PlakarKorp/plakar/subcommands/version"

	_ "github.com/PlakarKorp/integrations/fs/exporter"
	_ "github.com/PlakarKorp/integrations/fs/importer"
	_ "github.com/PlakarKorp/integrations/fs/storage"
	_ "github.com/PlakarKorp/integrations/http/storage"
	_ "github.com/PlakarKorp/integrations/ptar/storage"
	_ "github.com/PlakarKorp/integrations/stdio/exporter"
	_ "github.com/PlakarKorp/integrations/stdio/importer"
	_ "github.com/PlakarKorp/integrations/tar/importer"
)

var ErrCantUnlock = errors.New("failed to unlock repository")

// currentUser falls back to the environment when the cgo-less lookup
// fails, as it does for an LDAP account under cron (no /etc/passwd entry, no $USER).
func currentUser() (*user.User, error) {
	if u, err := user.Current(); err == nil {
		return u, nil
	}
	return userFromEnv()
}

func userFromEnv() (*user.User, error) {
	u := &user.User{
		Uid: strconv.Itoa(os.Getuid()),
		Gid: strconv.Itoa(os.Getgid()),
	}
	for _, name := range []string{"LOGNAME", "USER"} {
		if u.Username = os.Getenv(name); u.Username != "" {
			break
		}
	}
	if u.Username == "" {
		u.Username = u.Uid
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("could not determine current user: %w", err)
	}
	u.HomeDir = home
	return u, nil
}

// progName replaces the old flag.CommandLine.Name() in diagnostics.
func progName() string {
	if len(os.Args) == 0 {
		return "plakar"
	}
	return filepath.Base(os.Args[0])
}

func entryPoint() int {
	// default values
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		return 1
	}

	opt_cpuDefault := runtime.GOMAXPROCS(0)
	if opt_cpuDefault != 1 {
		opt_cpuDefault = opt_cpuDefault - 1
	}

	userDefault, err := currentUser()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: go away casper ! %s\n", progName(), err)
		return 1
	}

	hostnameDefault, err := os.Hostname()
	if err != nil {
		hostnameDefault = "localhost"
	}

	opt_machineIdDefault, err := machineid.ID()
	if err != nil {
		opt_machineIdDefault = uuid.NewSHA1(uuid.Nil, []byte(hostnameDefault)).String()
	}
	opt_machineIdDefault = strings.ToLower(opt_machineIdDefault)

	opt_configDefault, err := utils.GetConfigDir("plakar")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not get default config directory: %s\n", progName(), err)
		return 1
	}
	opt_cacheDefault, err := utils.GetCacheDir("plakar")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not get default cache directory: %s\n", progName(), err)
		return 1
	}
	opt_dataDefault, err := utils.GetDataDir("plakar")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not get default data directory: %s\n", progName(), err)
		return 1
	}

	// command line overrides, parsed by the cobra root command
	var opts globalOpts
	root := newRootCmd(&opts, defaults{
		configDir: opt_configDefault,
		cacheDir:  opt_cacheDefault,
		dataDir:   opt_dataDefault,
		cpuCount:  opt_cpuDefault,
	})

	// Completion is cobra's own business: it must not go through the
	// rewriting below, nor open a repository to answer.
	if args := os.Args[1:]; isCompletionRequest(args) {
		root.SetArgs(completionArgs(args))
		if err := root.Execute(); err != nil {
			return 1
		}
		return 0
	}

	// cmdArgs is what is left for the subcommand.
	normalized, cmdArgs, atRepository, hadAt, err := normalizeArgs(root, os.Args[1:])
	if err == nil {
		err = root.PersistentFlags().Parse(normalized)
	}
	if err != nil {
		// -h is a request, not a mistake.
		if errors.Is(err, pflag.ErrHelp) {
			root.SetOut(os.Stdout)
			root.Usage()
			return 0
		}
		fmt.Fprintf(os.Stderr, "%s: %s\n", progName(), err)
		root.Usage()
		return 2
	}

	// Locals, because a few of them are adjusted further down and the flag
	// struct should keep saying what the user typed.
	opt_config := opts.config
	opt_configdir := opts.configDir
	opt_cachedir := opts.cacheDir
	opt_datadir := opts.dataDir
	opt_cpuCount := opts.cpuCount
	opt_maxConcurrency := opts.maxConc
	opt_cpuProfile := opts.cpuProfile
	opt_memProfile := opts.memProfile
	opt_time := opts.time
	opt_trace := opts.trace
	opt_json := opts.json
	opt_stdio := opts.stdio
	opt_quiet := opts.quiet
	opt_silent := opts.silent
	opt_keyfile := opts.keyfile

	var interrupted bool

	ctx := appcontext.NewAppContext()
	defer ctx.Close()

	if hadAt {
		if atRepository == "" {
			fmt.Fprintf(os.Stderr, "%s: missing plakar repository\n", progName())
			return 1
		}
	}

	if len(cmdArgs) == 0 {
		fmt.Fprintf(os.Stderr, "%s: a subcommand must be provided\n", progName())
		listCmds(os.Stderr, "  ")
		return 1
	}

	// The command is resolved before the renderer, which it gets a say in.
	cmd, cmdPath, args := subcommands.Resolve(root, cmdArgs)
	if cmd == nil {
		fmt.Fprintf(os.Stderr, "%s: command not found: %s\n", progName(), cmdArgs[0])
		return 1
	}

	if c := cmd.CobraCommand(); c != nil {
		// matches subcommands.ParseCobra()
		c.Flags().SetInterspersed(false)
		if subcommands.HasHelpOpt(c.Flags(), args) {
			if err := subcommands.SubcommandUsage(os.Stdout, root, cmdPath); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %s\n", progName(), err)
				return 1
			}
			return 0
		}
	}

	if cmd.GetFlags()&subcommands.Quiet != 0 {
		opt_quiet = true
	}

	plainOutput := opt_silent || opt_stdio || opt_quiet || opt_trace != "" || !isTerminal()
	ctx.ProgressSummary = !plainOutput

	var renderer ui.UI
	if plainOutput {
		renderer = stdio.New(ctx)
	} else if opt_json {
		renderer = jsonui.New(ctx)
	} else {
		renderer = tui.New(ctx)
	}
	if err := renderer.Run(); err != nil {
		return 1
	}

	defer renderer.Stop()
	go func() {
		if err := renderer.Wait(); err != nil {
			if errors.Is(err, ui.ErrUserAbort) {
				interrupted = true
				ctx.Cancel(err)
			}
		}
	}()

	ctx.Quiet = opt_quiet
	ctx.Silent = opt_silent
	// to be removed when -config is removed vvvvv
	if opt_config != opt_configDefault {
		fmt.Fprintln(ctx.Stderr, "Option -config is deprecated, please use -configdir instead")
	}
	if opt_config != opt_configDefault && opt_configdir == opt_configDefault {
		opt_configdir = opt_config
	}
	// to be removed when -config is removed ^^^^^
	ctx.ConfigDir = opt_configdir
	err = ctx.ReloadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not load configuration: %s\n", progName(), err)
		return 1
	}

	ctx.Client = "plakar/" + utils.GetVersion()
	ctx.CWD = cwd

	cookiesDir := opt_cachedir
	err = os.MkdirAll(cookiesDir, 0700)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not get cookies directory: %s\n", progName(), err)
		return 1
	}

	cookiesManager, err := cookies.NewManager(cookiesDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", progName(), err)
		return 1
	}
	ctx.SetCookies(cookiesManager)
	defer ctx.GetCookies().Close()

	err = os.MkdirAll(opt_cachedir, 0700)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not get cache directory: %s\n", progName(), err)
		return 1
	}
	ctx.CacheDir = opt_cachedir
	ctx.SetCache(caching.NewManager(pebble.Constructor(opt_cachedir)))
	defer ctx.GetCache().Close()

	err = os.MkdirAll(opt_datadir, 0700)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not get data directory: %s\n", progName(), err)
		return 1
	}

	checkUpdate(ctx)

	// setup from default + override
	if opt_cpuCount <= 0 {
		fmt.Fprintf(os.Stderr, "%s: invalid -cpu value %d\n", progName(), opt_cpuCount)
		return 1
	}
	if opt_cpuCount > runtime.NumCPU() {
		fmt.Fprintf(os.Stderr, "%s: can't use more cores than available: %d\n", progName(), runtime.NumCPU())
		return 1
	}
	runtime.GOMAXPROCS(opt_cpuCount)

	if opt_maxConcurrency == 0 {
		opt_maxConcurrency = opt_cpuCount
	}
	if opt_maxConcurrency <= 0 {
		fmt.Fprintf(os.Stderr, "%s: invalid -concurrency value %d\n", progName(), opt_maxConcurrency)
		return 1
	}

	if opt_cpuProfile != "" {
		f, err := os.Create(opt_cpuProfile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: could not create CPU profile: %s\n", progName(), err)
			return 1
		}
		defer f.Close() // error handling omitted for example
		if err := pprof.StartCPUProfile(f); err != nil {
			fmt.Fprintf(os.Stderr, "%s: could not start CPU profile: %s\n", progName(), err)
			return 1
		}
		defer pprof.StopCPUProfile()
	}

	var secretFromKeyfile string
	if opt_keyfile != "" {
		data, err := os.ReadFile(opt_keyfile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: could not read key file: %s\n", progName(), err)
			return exitcodes.AuthFailure
		}
		secretFromKeyfile = strings.TrimSuffix(string(data), "\n")
	}

	ctx.OperatingSystem = runtime.GOOS
	ctx.Architecture = runtime.GOARCH
	ctx.Username = userDefault.Username
	ctx.Hostname = hostnameDefault
	ctx.MachineID = opt_machineIdDefault
	ctx.KeyFromFile = secretFromKeyfile
	ctx.ProcessID = os.Getpid()
	ctx.MaxConcurrency = opt_maxConcurrency

	logger := logging.NewLogger(renderer.Stdout(), renderer.Stderr())

	// start logging
	if !opt_quiet {
		logger.EnableInfo()
	}
	if opt_trace != "" {
		logger.EnableTracing(opt_trace)
	}

	ctx.SetLogger(logger)

	if err := setupPkgManager(ctx, opt_configdir, opt_datadir, opt_cachedir, renderer.Stderr()); err != nil {
		log.Fatalln(err.Error())
	}

	var repositoryPath string
	if hadAt {
		repositoryPath = atRepository
	} else {
		repositoryPath = os.Getenv("PLAKAR_REPOSITORY")
		if repositoryPath == "" {
			def := ctx.Config.DefaultRepository
			if def != "" {
				repositoryPath = "@" + def
			} else {
				repositoryPath = "fs:" + filepath.Join(userDefault.HomeDir, ".plakar")
			}
		}
	}

	storeConfig, err := ctx.Config.GetRepository(repositoryPath)
	if err != nil {
		logger.Stderr("%s: %s\n", progName(), err)
		return 1
	}

	// try to get the passphrase from env and store config so that it's
	// available to subcommands like create.
	passphrase, err := getPassphraseFromEnv(ctx, storeConfig)
	if err != nil {
		logger.Stderr("%s: %s\n", progName(), err)
		return exitcodes.AuthFailure
	}
	if passphrase != "" {
		ctx.KeyFromFile = passphrase
	}

	var store storage.Store
	var repo *repository.Repository

	if cmd.GetFlags()&subcommands.BeforeRepositoryOpen != 0 {
		// store and repo can stay nil
	} else if cmd.GetFlags()&subcommands.BeforeRepositoryWithStorage != 0 {
		store, err = storage.New(ctx.GetInner(), storeConfig)
		if err != nil {
			logger.Stderr("%s: %s\n", progName(), err)
			return 1
		}
		repo = repository.Inexistent(ctx.GetInner(), store)
	} else {
		var serializedConfig []byte
		store, serializedConfig, err = storage.Open(ctx.GetInner(), storeConfig)
		if err != nil {
			logger.Stderr("%s: failed to open the repository at %s: %s\n", progName(), storeConfig["location"], err)
			logger.Stderr("To specify an alternative repository, please use \"plakar at <location> <command>\".")
			return exitcodes.RepoNotFound
		}

		repoConfig, err := storage.NewConfigurationFromWrappedBytes(serializedConfig)
		if err != nil {
			logger.Stderr("%s: %s\n", progName(), err)
			return 1
		}

		if repoConfig.Version != versioning.FromString(storage.VERSION) {
			logger.Stderr("%s: incompatible repository version: %s != %s\n",
				progName(), repoConfig.Version, storage.VERSION)
			return exitcodes.RepoIncompatible
		}

		if err := utils.CheckPlaintext(storeConfig["location"], repoConfig.Encryption != nil); err != nil {
			logger.Stderr("%s: %s\n", progName(), err)
			return exitcodes.AuthFailure
		}

		if err := setupEncryption(ctx, repoConfig); err != nil {
			logger.Stderr("%s: %s\n", progName(), err)
			return exitcodes.AuthFailure
		}

		// Actual rebuild is always done by cached
		repo, err = repository.NewNoRebuild(ctx.GetInner(), ctx.GetSecret(), store, serializedConfig, true)
		if err != nil {
			logger.Stderr("%s: %s\n", progName(), err)
			return 1
		}
	}
	renderer.SetRepository(repo)

	ctx.StoreConfig = storeConfig

	t0 := time.Now()
	if err := cmd.Parse(ctx, args); err != nil {
		logger.Stderr("%s: %s\n", progName(), err)
		var usage subcommands.ErrUsage
		if errors.As(err, &usage) {
			return 2
		}
		return 1
	}

	c := make(chan os.Signal, 1)
	go func() {
		<-c
		ctx.Cancel(fmt.Errorf("interrupted"))
		interrupted = true
	}()
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-ctx.Done()
		if interrupted {
			logger.Stderr("%s: received interrupt signal, stopping gracefully...\n", progName())
		}
	}()

	var status int
	var report *reporting.Report

	// If we are working on a repo, rebuild the state.
	if cmd.GetFlags()&subcommands.BeforeRepositoryOpen == 0 && cmd.GetFlags()&subcommands.BeforeRepositoryWithStorage == 0 {
		status, err = cached.RebuildStateFromStore(ctx, repo.CacheID(), storeConfig, false)
		if err != nil {
			err = fmt.Errorf("failed to rebuild state: %w", err)
		} else {
			status, report, err = runCommand(ctx, cmd, repo)

		}
	} else {
		status, report, err = runCommand(ctx, cmd, repo)
	}

	t1 := time.Since(t0)

	// An error is a failure even when the command forgot to say so;
	if err != nil && status == 0 {
		status = exitcodes.Failure
	}

	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		err = context.Cause(ctx)
	}

	if repo != nil {
		if err := storeRun(ctx, cmd, repo, t0, report, err); err != nil {
			logger.Warn("could not store report: %s", err)
		}
	}

	if err != nil {
		logger.Stderr("%s: %s\n", progName(), utils.SanitizeText(err.Error()))
		if errors.Is(err, cached.ErrWrongVersion) {
			logger.Stderr("Wait for cached teardown and retry.")
		}
	}

	if repo != nil {
		err = repo.Close()
		if err != nil {
			logger.Warn("could not close repository: %s", err)
		}
	}

	if store != nil {
		err = store.Close(ctx)
		if err != nil {
			logger.Warn("could not close store: %s", err)
		}
	}

	if opt_time {
		fmt.Println("time:", t1)
	}

	if opt_memProfile != "" {
		f, err := os.Create(opt_memProfile)
		if err != nil {
			log.Fatal("could not create memory profile: ", err)
		}
		defer f.Close() // error handling omitted for example
		runtime.GC()    // get up-to-date statistics
		if err := pprof.WriteHeapProfile(f); err != nil {
			logger.Stderr("%s: could not write MEM profile: %d\n", progName(), err)
			return 1
		}
	}

	return status
}

func runCommand(ctx *appcontext.AppContext, cmd subcommands.Subcommand, repo *repository.Repository) (int, *reporting.Report, error) {
	if r, ok := cmd.(subcommands.Reporter); ok {
		return r.ExecuteReport(ctx, repo)
	}

	status, err := cmd.Execute(ctx, repo)
	return status, nil, err
}

// storeRun records what a command did, or why it failed.
func storeRun(ctx *appcontext.AppContext, cmd subcommands.Subcommand, repo *repository.Repository, start time.Time, report *reporting.Report, runErr error) error {
	reporter, ok := cmd.(subcommands.Reporter)
	if !ok || (report == nil && runErr == nil) {
		return nil
	}
	run, ok := reporter.DescribeRun()
	if !ok {
		return nil
	}
	run.Timestamp = start
	run.Took = time.Since(start)
	run.Report = report
	if runErr != nil {
		run.Error = utils.SanitizeText(runErr.Error())
	}

	store, err := reporting.OpenReportDB(ctx.CacheDir)
	if err != nil {
		return err
	}
	defer store.Close()

	return store.StoreRun(repo.CacheID(), &run)
}

func checkUpdate(ctx *appcontext.AppContext) {
	if _, ok := os.LookupEnv("DISABLE_SECURITY_CHECK"); ok {
		return
	}

	// best effort check if security or reliability fix have been issued
	rus, err := utils.CheckUpdate(ctx.CacheDir)
	if err != nil {
		return
	}
	if !rus.SecurityFix && !rus.ReliabilityFix {
		return
	}

	concerns := ""
	if rus.SecurityFix {
		concerns = "security"
	}
	if rus.ReliabilityFix {
		if concerns != "" {
			concerns += " and "
		}
		concerns += "reliability"
	}
	fmt.Fprintf(os.Stderr, "WARNING: %s concerns affect your current version, please upgrade to %s (+%d releases).\n",
		concerns, rus.Latest, rus.FoundCount)
}

func getPassphraseFromEnv(ctx *appcontext.AppContext, params map[string]string) (string, error) {
	if ctx.KeyFromFile != "" {
		return ctx.KeyFromFile, nil
	}

	if pass, ok := params["passphrase"]; ok {
		delete(params, "passphrase")
		return pass, nil
	}

	if cmd, ok := params["passphrase_cmd"]; ok {
		delete(params, "passphrase_cmd")
		pass, err := utils.GetPassphraseFromCommand(cmd)
		if err != nil {
			return "", fmt.Errorf("passphrase_cmd: %w", err)
		}
		return pass, nil
	}

	if pass, ok := os.LookupEnv("PLAKAR_PASSPHRASE"); ok {
		return pass, nil
	}

	return "", nil
}

func setupEncryption(ctx *appcontext.AppContext, config *storage.Configuration) error {
	if config.Encryption == nil {
		return nil
	}

	if ctx.KeyFromFile != "" {
		secret := []byte(ctx.KeyFromFile)
		key, err := encryption.DeriveKey(config.Encryption.KDFParams,
			secret)
		if err != nil {
			return err
		}

		if !encryption.VerifyCanary(config.Encryption, key) {
			return ErrCantUnlock
		}
		ctx.SetSecret(key)
		return nil
	}

	// fall back to prompting
	for range 3 {
		secret, err := utils.GetPassphrase("repository")
		if err != nil {
			return err
		}

		key, err := encryption.DeriveKey(config.Encryption.KDFParams,
			secret)
		if err != nil {
			return err
		}
		if encryption.VerifyCanary(config.Encryption, key) {
			ctx.SetSecret(key)
			return nil
		}
	}

	return ErrCantUnlock
}

func listCmds(out io.Writer, prefix string) {
	var last string
	var subs []string

	flush := func() {
		pre, post := " ", ""
		if len(subs) > 1 && subs[0] == "" {
			pre, post = " [", "]"
			subs = subs[1:]
		}
		subcmds := strings.Join(subs, " | ")
		fmt.Fprint(out, prefix, last, pre, subcmds, post, "\n")
	}

	all := subcommands.List()
	for _, cmd := range all {
		if len(cmd) == 0 || cmd[0] == "diag" || cmd[0] == "cached" {
			continue
		}

		if last == "" {
			goto next
		}

		if last == cmd[0] {
			if len(subs) > 0 && subs[len(subs)-1] != cmd[1] {
				subs = append(subs, cmd[1])
			}
			continue
		}

		flush()

	next:
		subs = subs[:0]
		last = cmd[0]
		if len(cmd) > 1 {
			subs = append(subs, cmd[1])
		} else {
			subs = append(subs, "")
		}
	}
	flush()
}

func main() {
	os.Exit(entryPoint())
}
