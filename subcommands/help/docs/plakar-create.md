PLAKAR-CREATE(1) - General Commands Manual

# NAME

**plakar-create** - Create a new Plakar repository

# SYNOPSIS

**plakar&nbsp;create**
\[**-hashing**&nbsp;*algorithm*]
\[**-no-compression**]
\[**-plaintext**]
\[**-weak-passphrase**]

# DESCRIPTION

The
**plakar create**
command creates a new Plakar repository at the specified path which defaults to
*~/.plakar*.

The options are as follows:

**-hashing** *algorithm*

> Set the hashing algorithm used for digests.
> The supported algorithms are
> **BLAKE3**,
> the default, and
> **SHA256**.

**-no-compression**

> Disable transparent compression for the repository.

**-plaintext**

> Disable transparent encryption for the repository.
> If specified, the repository will not use encryption.

**-weak-passphrase**

> Allow a weak passphrase to protect the repository.
> By default, a passphrase whose estimated entropy is below 80 bits
> is rejected.

# ENVIRONMENT

`PLAKAR_PASSPHRASE`

> Repository encryption password.

# EXIT STATUS

The **plakar-create** utility exits&#160;0 on success, and&#160;&gt;0 if an error occurs.

# SEE ALSO

plakar(1),
plakar-backup(1)

Plakar - May 5, 2026 - PLAKAR-CREATE(1)
