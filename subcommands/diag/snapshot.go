package diag

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/dustin/go-humanize"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

type DiagSnapshot struct {
	subcommands.SubcommandBase

	SnapshotID string
}

func (cmd *DiagSnapshot) CobraCommand() *cobra.Command {
	return &cobra.Command{
		Use: "diag snapshot",
	}
}

func (cmd *DiagSnapshot) Parse(ctx *appcontext.AppContext, args []string) error {
	rest, err := subcommands.ParseCobra(cmd, args)
	if err != nil {
		return err
	}

	if len(rest) < 1 {
		return fmt.Errorf("usage: %s snapshot SNAPSHOT", "diag snapshot")
	}

	cmd.RepositorySecret = ctx.GetSecret()
	cmd.SnapshotID = rest[0]

	return nil
}

func (cmd *DiagSnapshot) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	snap, _, err := locate.OpenSnapshotByPath(repo, cmd.SnapshotID)
	if err != nil {
		return 1, err
	}
	defer snap.Close()

	header := snap.Header

	indexID := header.GetIndexID()
	fmt.Fprintf(ctx.Stdout, "Version: %s\n", repo.Configuration().Version)
	fmt.Fprintf(ctx.Stdout, "SnapshotID: %s\n", hex.EncodeToString(indexID[:]))
	fmt.Fprintf(ctx.Stdout, "Timestamp: %s\n", header.Timestamp)
	fmt.Fprintf(ctx.Stdout, "Duration: %s\n", header.Duration)

	fmt.Fprintf(ctx.Stdout, "Name: %s\n", utils.SanitizeText(header.Name))
	fmt.Fprintf(ctx.Stdout, "Environment: %s\n", utils.SanitizeText(header.Environment))
	fmt.Fprintf(ctx.Stdout, "Perimeter: %s\n", utils.SanitizeText(header.Perimeter))
	fmt.Fprintf(ctx.Stdout, "Category: %s\n", utils.SanitizeText(header.Category))
	if len(header.Tags) > 0 {
		fmt.Fprintf(ctx.Stdout, "Tags: %s\n", utils.SanitizeText(strings.Join(header.Tags, ", ")))
	}

	if header.Identity.Identifier != uuid.Nil {
		fmt.Fprintln(ctx.Stdout, "Identity:")
		fmt.Fprintf(ctx.Stdout, " - Identifier: %s\n", header.Identity.Identifier)
		fmt.Fprintf(ctx.Stdout, " - PublicKey: %s\n", base64.RawStdEncoding.EncodeToString(header.Identity.PublicKey))
	}

	fmt.Fprintln(ctx.Stdout, "Context:")
	fmt.Fprintf(ctx.Stdout, " - MachineID: %s\n", utils.SanitizeText(header.GetContext("MachineID")))
	fmt.Fprintf(ctx.Stdout, " - Hostname: %s\n", utils.SanitizeText(header.GetContext("Hostname")))
	fmt.Fprintf(ctx.Stdout, " - Username: %s\n", utils.SanitizeText(header.GetContext("Username")))
	fmt.Fprintf(ctx.Stdout, " - OperatingSystem: %s\n", utils.SanitizeText(header.GetContext("OperatingSystem")))
	fmt.Fprintf(ctx.Stdout, " - Architecture: %s\n", utils.SanitizeText(header.GetContext("Architecture")))
	fmt.Fprintf(ctx.Stdout, " - NumCPU: %s\n", utils.SanitizeText(header.GetContext("NumCPU")))
	fmt.Fprintf(ctx.Stdout, " - GOMAXPROCS: %s\n", utils.SanitizeText(header.GetContext("GOMAXPROCS")))
	fmt.Fprintf(ctx.Stdout, " - ProcessID: %s\n", utils.SanitizeText(header.GetContext("ProcessID")))
	fmt.Fprintf(ctx.Stdout, " - Client: %s\n", utils.SanitizeText(header.GetContext("Client")))
	fmt.Fprintf(ctx.Stdout, " - CommandLine: %s\n", utils.SanitizeText(header.GetContext("CommandLine")))

	var indent int
	if len(header.Sources) > 1 {
		indent = 2
	}
	for i, source := range header.Sources {
		if indent > 0 {
			fmt.Fprintf(ctx.Stdout, "Source %d:\n", i)
		}
		printSourceSummary(ctx, &source, indent)
	}

	return 0, nil
}

func printSourceSummary(ctx *appcontext.AppContext, source *header.Source, indent int) {
	printLine := func(format string, a ...any) {
		fmt.Fprint(ctx.Stdout, strings.Repeat(" ", indent))
		fmt.Fprintf(ctx.Stdout, format+"\n", a...)
	}
	printLine("VFS: %x", source.VFS)

	printLine("Importer:")
	printLine(" - Type: %s", utils.SanitizeText(source.Importer.Type))
	printLine(" - Origin: %s", utils.SanitizeText(source.Importer.Origin))
	printLine(" - Directory: %s", utils.SanitizeText(source.Importer.Directory))

	printLine("Summary:")
	printLine(" - Directories: %d", source.Summary.Directory.Directories+source.Summary.Below.Directories)
	printLine(" - Files: %d", source.Summary.Directory.Files+source.Summary.Below.Files)
	printLine(" - Symlinks: %d", source.Summary.Directory.Symlinks+source.Summary.Below.Symlinks)
	printLine(" - Devices: %d", source.Summary.Directory.Devices+source.Summary.Below.Devices)
	printLine(" - Pipes: %d", source.Summary.Directory.Pipes+source.Summary.Below.Pipes)
	printLine(" - Sockets: %d", source.Summary.Directory.Sockets+source.Summary.Below.Sockets)
	printLine(" - Setuid: %d", source.Summary.Directory.Setuid+source.Summary.Below.Setuid)
	printLine(" - Setgid: %d", source.Summary.Directory.Setgid+source.Summary.Below.Setgid)
	printLine(" - Sticky: %d", source.Summary.Directory.Sticky+source.Summary.Below.Sticky)

	printLine(" - Objects: %d", source.Summary.Directory.Objects+source.Summary.Below.Objects)
	printLine(" - Chunks: %d", source.Summary.Directory.Chunks+source.Summary.Below.Chunks)
	printLine(" - MinSize: %s (%d bytes)", humanize.IBytes(min(source.Summary.Directory.MinSize, source.Summary.Below.MinSize)), min(source.Summary.Directory.MinSize, source.Summary.Below.MinSize))
	printLine(" - MaxSize: %s (%d bytes)", humanize.IBytes(max(source.Summary.Directory.MaxSize, source.Summary.Below.MaxSize)), max(source.Summary.Directory.MaxSize, source.Summary.Below.MaxSize))
	printLine(" - Size: %s (%d bytes)", humanize.IBytes(source.Summary.Directory.Size+source.Summary.Below.Size), source.Summary.Directory.Size+source.Summary.Below.Size)
	printLine(" - MinModTime: %s", time.Unix(min(source.Summary.Directory.MinModTime, source.Summary.Below.MinModTime), 0))
	printLine(" - MaxModTime: %s", time.Unix(max(source.Summary.Directory.MaxModTime, source.Summary.Below.MaxModTime), 0))
	printLine(" - MinEntropy: %f", min(source.Summary.Directory.MinEntropy, source.Summary.Below.MinEntropy))
	printLine(" - MaxEntropy: %f", max(source.Summary.Directory.MaxEntropy, source.Summary.Below.MaxEntropy))
	printLine(" - HiEntropy: %d", source.Summary.Directory.HiEntropy+source.Summary.Below.HiEntropy)
	printLine(" - LoEntropy: %d", source.Summary.Directory.LoEntropy+source.Summary.Below.LoEntropy)
	printLine(" - MIMEAudio: %d", source.Summary.Directory.MIMEAudio+source.Summary.Below.MIMEAudio)
	printLine(" - MIMEVideo: %d", source.Summary.Directory.MIMEVideo+source.Summary.Below.MIMEVideo)
	printLine(" - MIMEImage: %d", source.Summary.Directory.MIMEImage+source.Summary.Below.MIMEImage)
	printLine(" - MIMEText: %d", source.Summary.Directory.MIMEText+source.Summary.Below.MIMEText)
	printLine(" - MIMEApplication: %d", source.Summary.Directory.MIMEApplication+source.Summary.Below.MIMEApplication)
	printLine(" - MIMEOther: %d", source.Summary.Directory.MIMEOther+source.Summary.Below.MIMEOther)

	printLine(" - Errors: %d", source.Summary.Directory.Errors+source.Summary.Below.Errors)
}
