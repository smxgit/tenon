# Installation

You need two things: **Go** itself, and the **`tenon` command**, which
creates applications and runs them while you work.

## Install Go

Tenon needs Go **1.27 or later**. Download the installer for your system
from [go.dev/dl](https://go.dev/dl/) and follow the steps; then open a
new terminal and check:

```sh
go version
```

It should print something like `go version go1.27.0 darwin/arm64`.

## Install the tenon command

<<< @/code/snippets/install.sh#install

::: info Since v0.8
The guide follows Tenon's development version: until v0.8.0 is
released, the command is installed from `main`, as above. The day v0.8.0
is out, this page will say `@latest`.
:::

Check that it works:

```sh
tenon version
```

::: tip Go corner
`go install` downloads a Go program, compiles it and puts the executable
in the `bin` folder of your Go workspace (`go env GOPATH` prints where,
usually `~/go`). If your terminal answers `tenon: command not found`, add
that folder to your `PATH`: on macOS and Linux, add
`export PATH="$PATH:$(go env GOPATH)/bin"` to your shell's profile
(`~/.zshrc` or `~/.bashrc`) and open a new terminal.
:::

## An editor

Any editor works. [Visual Studio Code](https://code.visualstudio.com)
with the **Go** extension and the **templ** extension gives you
completion, errors as you type and formatting on save, for Go files and
for `.templ` files.

Next: [create your first application](./quick-start).
