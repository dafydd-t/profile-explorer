# profile-explorer

This is a [gcx](https://github.com/grafana/gcx) extension for exploring Pyroscope profiles as an interactive flamegraph in your terminal. It is heavily inspired by https://github.com/simonswine/lptm, but written in Go, and as a gcx extension.

![CPU flamegraph](docs/flame.png)

You can:
- type to filter to select a datasource and service
- navigate the flamegraph with keyboard and mouse
- sort by self or total
- change the profule type, time range & label selector
- open the same view in Grafana
- has a `--no-tui` flag which prints the heaviest functions in a JSON format

All data requests go through gcx, so the extension does not handle any credentials or config.

## Install

Requires gcx 1.11.0 or later, for the extensions functionality

```sh
gcx ext install https://github.com/dafydd-t/profile-explorer.git
```

gcx installs the latest release for your OS and architecture. The windows executable is not tested.

## Usage

```sh
# pick a datasource and a service from lists
gcx ext profile-explorer

# open one service's CPU profile straight away
gcx ext profile-explorer -d grafanacloud-profiles -s checkout

# in-use memory over the last 6 hours, in another gcx context
gcx --context prod ext profile-explorer -s checkout -t inuse_space --since 6h

# any label selector
gcx ext profile-explorer -e '{service_name="checkout", namespace="prod"}'
```

| Flag | |
| --- | --- |
| `-d, --datasource UID` | Pyroscope datasource; skips the datasource list (picked for you when there's only one) |
| `-s, --service NAME` | `service_name` to load on start |
| `-e, --expr SELECTOR` | label selector to load on start |
| `-t, --profile-type TYPE` | profile type ID, or a unique part of one such as `inuse_space` (default: CPU) |
| `--since RANGE` | `5m`, `15m`, `1h`, `3h`, `6h`, `12h`, `24h`, `2d` or `7d` (default `1h`) |
| `--no-tui` | print the heaviest functions as JSON instead |
| `--top N` | functions to print with `--no-tui` (default 20) |

### Keys

Press `?` in the explorer for the full list.

| Key | |
| --- | --- |
| `hjkl` / arrows | move between frames: siblings left and right, callers up, callees down |
| `enter` / `z`, click | zoom into the selected frame |
| `esc` / `u` | zoom out |
| `0` / `g` | reset zoom |
| `/`, `n` / `N` | search, next and previous match |
| `tab` | toggle the top-functions table; `s` changes its sort |
| `c` | colour by package or by self time |
| `p` | pick a profile type |
| `t` / `T` | longer or shorter time range |
| `e` | edit the label selector |
| `r` | reload |
| `o` | open in Grafana Profiles Drilldown |
| `y` | copy the selected function name |
| `S` | back to the service list |
| `q` | quit |

### JSON output

With `--no-tui`, or when gcx isn't running interactively (agent mode, piped output), the explorer prints a summary instead of starting the TUI:

```sh
gcx ext profile-explorer -d grafanacloud-profiles -s checkout --no-tui --top 3
```

```json
{
  "datasource": "grafanacloud-profiles",
  "profileType": "process_cpu:cpu:nanoseconds:cpu:nanoseconds",
  "query": "{service_name=\"checkout\"}",
  "since": "1h",
  "unit": "nanoseconds",
  "total": 427316000000,
  "link": "https://example.grafana.net/a/grafana-pyroscope-app/...",
  "top": [
    {"name": "runtime.futex", "self": 21710000000, "total": 21710000000, "selfPercent": 5.1, "totalPercent": 5.1}
  ]
}
```


## Local development

```sh
mise run build              # bin/profile-explorer
gcx ext install .           # install the working copy; rebuilds need no reinstall
mise run gate               # full lint, tests and goreleaser check, for running before release
```

### Releasing

Update the manifest to reference the tag you are about to make, then commit and push the manifest changes, and a tag.

```sh
mise run release-prep 0.2.0
git commit -am "release v0.2.0"
git tag -m v0.2.0 v0.2.0
git push origin main v0.2.0 # this pushed the manifest changes directly to main
```

The CI makes the archives.
