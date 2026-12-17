PLAKAR-PKG-SHOW(1) - General Commands Manual

# NAME

**plakar-pkg-show** - Show installed Plakar plugins

# SYNOPSIS

**plakar&nbsp;pkg&nbsp;show**
\[**-available**]
\[**-devel**]
\[**-long**]
\[**-signers**]

# DESCRIPTION

The
**plakar pkg show**
command shows the currently installed plugins.

The options are as follows:

**-available**

> Instead of installed packages,
> show the set of prebuilt packages available for this system.

**-devel**

> Use the integration devel tree.

**-long**

> Show the full package name.

**-signers**

> Show which key signed each installed package.

# FILES

*~/.cache/plakar/plugins/*

> Plugin cache directory.
> Respects
> `XDG_CACHE_HOME`
> if set.

*~/.local/share/plakar/plugins*

> Plugin directory.
> Respects
> `XDG_DATA_HOME`
> if set.

# SEE ALSO

plakar-pkg-add(1),
plakar-pkg-build(1),
plakar-pkg-create(1),
plakar-pkg-rm(1)

Plakar - August 26, 2026 - PLAKAR-PKG-SHOW(1)
