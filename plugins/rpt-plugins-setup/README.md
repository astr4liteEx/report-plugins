# rpt-plugins-setup

`rpt plugins-setup` installs what the stock plugins need besides themselves: the backends they wrap, and the rpt-tui chains. It is the only rpt-plugins command that uses the network.

```sh
rpt plugins-setup             # both
rpt plugins-setup backends    # only the backends
rpt plugins-setup chains      # only the chains
```

## Backends

`backends` downloads rumdl, harper-cli, Vale and betterleaks at the versions pinned in the [themis](https://github.com/astr4liteEx/themis) tool's `versions` file, checks each download's sha256 against the pin, and installs each into `~/.local/share/themis/backends/<name>-<version>/` (under `$XDG_DATA_HOME` when set). A backend already there is left alone. `themis setup` does the same.

It picks the build for the running OS and arch: linux or darwin, amd64 or arm64. On any other platform it exits 3 with one line.

## Chains

`chains` writes `~/.config/rpt-tui/chains.d/rpt-plugins.yaml` (under `$XDG_CONFIG_HOME` when set), replacing the whole file. It never touches rpt-tui's `config.yaml`, so a chain you define there with the same name keeps precedence. See [the chains](../../chains/README.md).

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Installed |
| 2 | Usage error: an argument other than `backends` or `chains` |
| 3 | A download, checksum or write failed, or no build for this platform |
