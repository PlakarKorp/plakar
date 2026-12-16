PLAKAR-PKG-CREATE(1) - General Commands Manual

# NAME

**plakar-pkg-create** - Package a plugin

# SYNOPSIS

**plakar&nbsp;pkg&nbsp;create**
\[**-container**]
\[**-image-ref**&nbsp;*reference*]
\[**-out**&nbsp;*file*]
*manifest.yaml*&nbsp;*version*

# DESCRIPTION

The
**plakar pkg create**
assembles a plugin using the provided
plakar-pkg-manifest.yaml(5)
and version.

All the files needed for the plugin need to be already available,
i.e. executables must already be built.

All external files must reside in the same directory as the
*manifest.yaml*
or in subdirectories.

The options are as follows:

**-container**

> Build a container image from the
> *Dockerfile*
> next to the manifest and package a reference to it
> instead of executables.
> This option is only supported on Linux.

**-image-ref** *reference*

> Record
> *reference*
> as the registry reference the image is pulled from.
> This option requires
> **-container**.

**-out** *file*

> Write the plugin package to
> *file*.
> By default, the package is written to
> *name\_version\_os\_arch.ptar*
> in the current directory.

# SEE ALSO

plakar-pkg-add(1),
plakar-pkg-build(1),
plakar-pkg-rm(1),
plakar-pkg-show(1),
plakar-pkg-manifest.yaml(5)

Plakar - July 11, 2025 - PLAKAR-PKG-CREATE(1)
