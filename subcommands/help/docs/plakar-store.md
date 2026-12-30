PLAKAR-STORE(1) - General Commands Manual

# NAME

**plakar-store** - Manage Plakar store configurations

# SYNOPSIS

**plakar&nbsp;store**
*subcommand&nbsp;...*

# DESCRIPTION

The
**plakar store**
command manages the Plakar store configurations.

The configuration consists in a set of named entries, each of them
describing a Plakar store holding backups.

A store is defined by at least a location, specifying the storage
implementation to use, and some storage-specific parameters.

The subcommands are as follows:

**add** *name* *location* \[*option*=*value ...*]

> Create a new store entry identified by
> *name*
> with the specified
> *location*.
> Specific additional configuration parameters can be set by adding
> *option*=*value*
> parameters.

**check** *name*

> Check whether the store identified by
> *name*
> is properly configured.

**import**
\[**-config** *location*]
\[**-overwrite**]
\[**-rclone**]
\[*sections ...*]

> Import store configurations from various sources including files,
> piped input, or rclone configurations.

> By default, reads from stdin, allowing for piped input from other commands.

> The
> **-config**
> option specifies a file or URL to read the configuration from.

> The
> **-overwrite**
> option allows overwriting existing store configurations with
> the same names.

> The
> **-rclone**
> option treats the input as an rclone configuration, useful for
> importing rclone remotes as Plakar stores.

> Specific sections can be imported by listing their names.

> Sections can be renamed during import by appending
> **:**&zwnj;*newname*.

> For detailed examples and usage patterns, see the
> [https://plakar.io/docs/v1.1.0/guides/importing-configurations/](https://plakar.io/docs/v1.1.0/guides/importing-configurations/)
> Importing Configurations
> guide.

**ping** *name*

> Try to connect to the store identified by
> *name*
> to make sure it is reachable.

**rm** *name*

> Remove the store identified by
> *name*
> from the configuration.

**set** *name* \[*option*=*value ...*]

> Set the
> *option*
> to
> *value*
> for the store identified by
> *name*.
> Multiple option/value pairs can be specified.

**show** \[**-secrets**] \[*name ...*]

> Display the current stores configuration.
> If
> **-secrets**
> is specified, sensitive information such as passwords or tokens will be shown.

**unset** *name* \[*option ...*]

> Remove the
> *option*
> for the store entry identified by
> *name*.

## ENCRYPTION OPTIONS

A store holding an encrypted repository needs a passphrase to be
unlocked, and one of the following options provides it without a
terminal:

**passphrase**

> The passphrase itself.
> It is kept in the configuration file, and
> **show**
> hides it unless
> **-secrets**
> is given.

**passphrase\_cmd**

> A command whose single line of standard output is the passphrase, for
> when the secret should stay out of the configuration file.

A store carrying neither option is prompted for on the terminal, which
is why an unattended backup or synchronization needs one of them.

## HTTP AND HTTPS STORE OPTIONS

When using an
**http://**
or
**https://**
location, the following additional options are available:

**allow\_cross\_host\_redirects**

> Optional, set to
> **true**
> to follow a redirect to a different host.
> By default only redirects to the same host are followed.
> A redirect that changes the scheme,
> such as from HTTPS to HTTP,
> is always refused.

**auth\_token**

> Bearer token sent in the
> "Authorization"
> header for every request.

**insecure**

> Optional, set to
> **true**
> to opt-in the usage of the
> **auth\_token**
> on HTTP plaintext connections.

**timeout**

> Per-request timeout, default to
> "5m"
> i.e. five minutes .

**tls\_no\_verify**

> Set to
> **true**
> to disable TLS certificate verification.
> Useful when the server uses a self-signed certificate.

# EXIT STATUS

The **plakar-store** utility exits&#160;0 on success, and&#160;&gt;0 if an error occurs.

# SEE ALSO

plakar(1)

Plakar - May 5, 2026 - PLAKAR-STORE(1)
