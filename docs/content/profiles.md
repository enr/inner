---
title: Profiles
description: Profile TOML configuration reference for inner sandboxes
weight: 3
---



A **profile** is a TOML file that fully describes a sandbox environment. Profiles are stored in `~/.config/inner/profiles/<name>.toml`.

**Local (per-directory) profiles** can be placed in `.config/inner/profiles/` inside the current working directory. They are discovered automatically and shown with a `[local]` tag in `inner profile list`. When a local profile has the same name as a global one, the **local profile takes precedence** — `inner run -p foo` will load `.config/inner/profiles/foo.toml` rather than `~/.config/inner/profiles/foo.toml`. The shadowed global profile is hidden in the default list view and visible only with `inner profile list --wide`.

Because the workdir is writable from inside the sandbox, a run can create or change the project profiles and project config files that the next run loads — an agent asked to "set up inner for this repo" will do exactly that. `inner run` does not block it; when the run ends it lists every inner configuration file that was created, modified or removed (project config files in the workdir and its parents, `.config/inner/profiles/`, and `~/.config/inner/`), so you can review them before the next run:

```
inner: warning: this run changed inner configuration that later runs load:
  created   ~/src/app/.config/inner/profiles/claude-interactive.toml
  review them before the next run: a profile can open the network, un-hide credentials or forward host variables
```

Alternatively, you can pass a **file path** directly to `-p`/`--profile`. A value that contains `/`, starts with `~` or ends in `.toml` is a file path and is loaded as-is (relative paths are tried against the current directory); anything else is a profile name looked up in the profiles directory, even when a file or folder with that name exists in the current directory — so `-p rust` keeps loading the `rust` profile from a project that has a `rust/` folder. This lets you use local or project-specific profile files without installing them in `~/.config/inner/profiles/`:

```bash
inner run -p profiles/inner-dev.toml
inner run -p /tmp/my-test-profile.toml
```

You can also pass an **HTTPS URL**. `inner` downloads the TOML, validates it, and uses it for that single run — nothing is written to disk:

```bash
inner run -p https://raw.githubusercontent.com/acme/profiles/main/claude-restricted.toml
```

A downloaded profile is **untrusted input**: it decides the entrypoint, the network,
the environment and which credentials stay visible, so one URL would otherwise mean
"run this command on my machine with my secrets". `inner` therefore:

1. **hardens it** — `inherit_all` is ignored, `[env] inherit` entries whose name looks
   like a secret (`*TOKEN*`, `*SECRET*`, `*KEY*`, …) are dropped, `[sandbox] allow`
   keys that un-hide credentials or hand over a container socket are removed,
   `pid_namespace = false`, `git_dir = "rw"`, `git_scan = false` and `clipboard = true` are ignored,
   mounts that move a hidden path elsewhere and published ports on a non-loopback
   address are dropped, and `$VAR` references resolve without your environment
   (the full list is in [`inner run` from a URL](commands.md#profiles-downloaded-from-a-url));
2. **asks** — it prints what the profile still requests (command, network, published
   ports, home mode, capabilities, every mount) and waits for a `y/N` answer. `--yes` does *not*
   answer this prompt; `--allow-remote` accepts it without prompting, which is also
   what a non-interactive run must pass;
3. **can pin the content** — `--sha256 <digest>` refuses to run if the URL serves
   different bytes than the ones you reviewed. The digest of every download is
   printed, ready to be pinned.

```bash
# Review it, then accept the prompt
inner run -p https://example.com/custom.toml

# Non-interactive, pinned to the exact content that was reviewed
inner run -p https://example.com/custom.toml --allow-remote --sha256 3f9a…

# Opt out of the hardening (the profile gets the sandbox it asks for)
inner run -p https://example.com/custom.toml --trust-remote
```

`--trust-remote` implies consent and disables step 1 — use it only for a profile you
control.

To permanently install a remote profile, use [`inner profile install`](#inner-profile-install).

## Built-in Profiles

These profiles are embedded in the binary and installed automatically on first run (`inner init`):

| Name | Description |
|------|-------------|
| `shell` | Interactive bash shell, no network — **default for new installations** |
| `shell-oneshot` | Run a single shell command in sandbox (no network) |
| `claude-interactive` | Claude Code interactive session, network enabled |
| `claude-one-shot` | Claude Code non-interactive, `--dangerously-skip-permissions` |
| `gemini-interactive` | Gemini CLI interactive session, network enabled |
| `gemini-one-shot` | Gemini CLI non-interactive, `--yolo` |
| `cursor-interactive` | Cursor Agent interactive session, network enabled |

The agent profiles (`claude-*`, `gemini-*`, `cursor-*`) run with
[`home = "isolated"`](#home-filesystem-model): the agent starts on an empty home
directory and sees only what the profile allowlists. The two `shell` profiles
keep the default `host-ro` model — they are meant for your own hands, where an
empty home would hide the dotfiles and tools that make the shell useful.

Existing installations are not modified: `inner init` never overwrites a profile
you already have. See [migrating an existing profile](#migrating-to-isolated-home).

Inspect any built-in profile — or, with no argument, the current one (the
profile a bare `inner run` would use):

```bash
inner profile show claude-interactive
inner profile show
```

## Contrib Profiles

Additional profiles are available in the [`contrib/profiles/`](https://github.com/enr/inner/tree/main/contrib/profiles) folder of the repository. They cover more specific setups (container support, language toolchains) and can be installed on demand with `inner profile install`:

| Name | Description | Requires |
|------|-------------|----------|
| `shell-containers` | Interactive bash shell with Podman rootless support | Podman |
| `shell-with-claude` | Interactive bash shell with Claude Code available | Claude Code |
| `claude-containers` | Claude Code agent with Podman rootless support | Podman |
| `java-maven` | Interactive shell with Java + Maven + Podman | `shell-containers` |
| `java-gradle` | Interactive shell with Java + Gradle + Podman | `shell-containers` |
| `java-21` | Interactive shell pinned to a specific JDK via `path_prepend` (no container runtime) | `shell` |
| `node-22` | Interactive shell pinned to a specific Node.js via `path_prepend` | `shell` |
| `rust` | Interactive shell for Rust projects (cargo registry and rustup toolchain mounted) | Rust toolchain |
| `rust-claude` | Claude Code agent for Rust projects | `claude-interactive` (built-in) |
| `opencode` | Interactive OpenCode agent, network enabled | OpenCode |
| `openclaw` | OpenClaw gateway: dedicated state dir, allowlist network, Control UI published on `127.0.0.1:18789` | OpenClaw (Node 22+) |

Contrib profiles that `extends` an agent profile (`claude-containers`,
`rust-claude`, `shell-with-claude`) inherit its
[`home = "isolated"`](#home-filesystem-model) and its allowlist, and add the
mounts their own toolchain needs (`~/.cargo`, `~/.local/share/containers`, …).
The `opencode` and `openclaw` contrib profiles declare the same model directly.
`openclaw` keeps the gateway's state in `~/.local/share/inner/openclaw`
(create it first), never in the host's own `~/.openclaw`; the comments at the
top of the file cover onboarding and what the sandbox does not protect. The shell and
toolchain profiles (`shell-containers`, `java-*`, `rust`) stay on `host-ro`, like
the built-in `shell` they extend.

Install a contrib profile (name is derived from the URL automatically):

```bash
# Base URL for contrib profiles
BASE=https://raw.githubusercontent.com/enr/inner/main/contrib/profiles

inner profile install $BASE/shell-containers.toml
inner profile install $BASE/shell-with-claude.toml
inner profile install $BASE/claude-containers.toml

# Java toolchains depend on shell-containers — install that first
inner profile install $BASE/shell-containers.toml
inner profile install $BASE/java-maven.toml
inner profile install $BASE/java-gradle.toml

# java-21 and node-22 extend the built-in "shell" profile — no other dependency
inner profile install $BASE/java-21.toml
inner profile install $BASE/node-22.toml

# OpenClaw gateway — needs its state directory first
mkdir -p ~/.local/share/inner/openclaw
inner profile install $BASE/openclaw.toml
```

Or use a profile directly without installing it:

```bash
inner run -p $BASE/shell-containers.toml
```

---

## Profile Structure

```toml
schema_version = "1"
name          = "my-profile"
description   = "Human-readable description"
extends       = ""     # optional: name or path of a base profile to inherit from
experimental  = false  # set to true to prevent inner run from starting

[sandbox]
# ...

[mounts]
# ...

[env]
# ...

[git]
# ...

[entrypoint]
# ...

[output]
# ...

[noop]
# ...

[verify.custom]
# ...
```

---

## Profile Inheritance (`extends`)

A profile can inherit from a base profile using the `extends` field. The child profile starts as a complete copy of the base and then applies its own fields on top — only the fields explicitly declared in the child file take effect.

```toml
extends = "claude"          # name of a profile in ~/.config/inner/profiles/
# or
extends = "~/my-base.toml"  # explicit file path (~ and absolute paths supported)
```

### Merge semantics

| Type | Behaviour |
|------|-----------|
| Scalar (`bool`, `string`, `int`) | Child wins only when the key is explicitly present in the child file. A missing key keeps the base value, including `false` booleans. |
| Slice (`allow`, `capabilities`, `home_allow`, `network_allow`, `network_deny`, `publish`, `env.inherit`, `noop.block`, `git.strip_sections`) | Union: base items first, then any new items from the child. Duplicates are removed. |
| Slice (`env.path_prepend`) | Union, but in **reverse** order from the other slices: child items first, then any new items from the base. This makes the child (the more specific profile) win PATH resolution. Duplicates are removed. |
| Map (`mounts`, `env.set`, `noop.rewrite`, `git.overrides`) | Merge: all base entries kept; child entries added or override matching keys. |
| `verify.custom.checks` | Append: base checks first, child checks after. |
| `name` | Never inherited: the merged profile takes the child's `name`, or the child's file name when it declares none. |

### Example

```toml
# ~/.config/inner/profiles/claude.toml  (base)
[sandbox]
allow = ["ssh-keys"]

[entrypoint]
cmd         = "claude"
interactive = true
tui         = true

[output]
timeout_seconds = 3600
```

```toml
# ~/.config/inner/profiles/claude-net.toml  (child)
extends     = "claude"
description = "Claude with network access"

[sandbox]
network = true
allow   = ["docker-socket"]  # merged with base: ["ssh-keys", "docker-socket"]

[output]
timeout_seconds = 7200       # overrides base value
```

### Chaining

Inheritance chains are supported — `A extends B extends C` produces the result of applying B on C, then A on that. Cycles are detected and reported as an error.

`inner profile explain A` shows the merged result with the layer each value comes from.

### `extends` resolution

If the value contains `/`, starts with `~`, or is an absolute path, it is treated as a file path (with `~` expansion). Otherwise it is looked up by name in `~/.config/inner/profiles/` only — a local profile in `.config/inner/profiles/` is not considered, which is what lets a local profile extend the global one of the same name. To extend another local profile, give its path.

---

## Top-level fields

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `schema_version` | string | — | Must be `"1"` |
| `name` | string | — | Profile identifier |
| `description` | string | `""` | Human-readable description shown in `inner profile list` |
| `extends` | string | `""` | Name or path of the base profile to inherit from (see above) |
| `workspaces_path` | string | `""` | Override the global `workspaces_path` for this profile (see [`[mounts]` — workspace directories](#workspace-directories-workspaces_path)) |
| `experimental` | bool | `false` | When `true`, `inner run` refuses to start with an error. The profile remains visible in `inner profile list` with an `[experimental]` prefix. Use this to keep a work-in-progress profile in the repository without accidentally running it. |
| `capabilities` | list | `[]` | Named integrations to activate for this sandbox (e.g. `["claude"]`). Each capability injects preconfigured mounts at runtime without requiring explicit `[mounts]` entries. See [Capabilities](#capabilities). |

---

## `[sandbox]`

Controls top-level sandbox behavior.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `network` | bool | `false` | Legacy on/off switch. Still honoured; `network_mode` is the field to reach for. |
| `network_mode` | string | from `network` | `"off"`, `"full"` or `"allowlist"`. See [network — allowlist mode](#network-allowlist-mode). |
| `network_allow` | list | `[]` | Destinations reachable in allowlist mode, or `"@group"` references. Unioned with what the profile's capabilities contribute. |
| `network_deny` | list | `[]` | Destinations subtracted from that union. The only way to narrow it. |
| `publish` | list | `[]` | Host ports forwarded into the sandbox, `[HOST_IP:]PORT[:SANDBOX_PORT]`. See [`publish`](#publish-host-ports). |
| `clipboard` | bool | `false` | Forward clipboard (requires display server) |
| `pid_namespace` | bool | `true` | Give the sandbox a private PID namespace (`--unshare-pid`). See below. |
| `home` | string | `"host-ro"` | Filesystem model applied to `$HOME`: `"host-ro"` (readable, minus the hidden credential list) or `"isolated"` (empty tmpfs, allowlist). See [`home`](#home-filesystem-model). |
| `home_allow` | list | `[]` | Paths put back read-only inside an isolated home. Only used with `home = "isolated"`. |
| `git_dir` | string | `"protected"` | How the `.git` directory of a repository inside a writable mount is exposed: `"protected"`, `"ro"` or `"rw"`. See [`git_dir`](#git-dir-repository-protection). |
| `allow` | list | `[]` | Explicitly permit sensitive resources (see below) |
| `cgroup_manager` | string | auto (`cgroupfs`) | Cgroup manager used by rootless Podman **inside** the sandbox. Only meaningful with `nested-user-ns`. See [`cgroup_manager`](#cgroup_manager-rootless-podman-inside-the-sandbox). |
| `limits` | table | auto-detected | CPU / memory / process-count caps for the run (see [`[sandbox.limits]`](#sandbox-limits-resource-limits)) |

### `pid_namespace` — process isolation

When `true` (the default) the sandbox runs in its own PID namespace and cannot
see host processes. This prevents a sandboxed agent from reading
`/proc/<pid>/environ` of your other processes (which would leak secrets like
`AWS_*` / `GITHUB_TOKEN` exported in another shell) or signalling them.

Leave this on. Set it to `false` **only** as an emergency escape hatch if an
interactive TUI app misbehaves on an unusual kernel/bubblewrap combination:

```toml
[sandbox]
pid_namespace = false   # NOT recommended — host processes become visible
```

PID isolation does **not** break TUI apps: `inner` never passes
`--new-session` (the flag that would detach the controlling terminal), so
`--unshare-pid` is safe for claude, gemini, and interactive shells.

### `home` — filesystem model for the home directory {#home-filesystem-model}

`inner` bind-mounts the host root read-only, so **writes** are contained by
default. `home` decides what the sandbox can *read* inside `$HOME`.

| Mode | Model | What the sandbox sees under `$HOME` |
|------|-------|--------------------------------------|
| `"host-ro"` (default) | **denylist** | Everything, read-only, except the hard-coded credential list (`~/.ssh`, `~/.aws`, `~/.netrc`, …) hidden by the isolator and the keys you leave out of `allow`. |
| `"isolated"` | **allowlist** | Nothing. `$HOME` is replaced by an empty *writable* tmpfs; only `home_allow` entries, `[mounts]` destinations, capability directories and the workdir are visible. |

Only `$HOME` inverts. System paths (`/usr`, `/etc`, `/lib*`, `/opt`, …) stay
read-only bind-mounted in both modes, so toolchains keep working.

`host-ro` protects a fixed set of secrets. It does **not** protect the
confidentiality of the rest of your home: browser cookie databases, `~/.config/gh`,
`.env` files anywhere in the tree, your documents and your source code are all
readable, and the hidden list silently rots as tools invent new token paths.
That is why every built-in agent profile now ships with `home = "isolated"`.

```toml
[sandbox]
home = "isolated"
# Put back, read-only, what the agent actually needs. Entries that do not exist
# on this machine are skipped, so one list works across machines.
home_allow = [
  "~/.local/bin",   # agent CLI installed by a native installer
  "~/.nvm",         # node runtime
  "~/.asdf",
]
```

Notes:

- The isolated home is **writable**: the agent can create `~/.cache`, `~/.config`
  and anything else it needs. Those writes live in the tmpfs and disappear with
  the run.
- `home_allow` is read-only by design. For a writable re-exposure use a
  `[mounts]` entry with `mode = "rw"` (or [`safe-rw`](#safe-rw) for a copy).
- Mount destinations under an isolated home do not need to exist on the host:
  bubblewrap creates them inside the tmpfs.
- `home_allow` does **not** override [`allow`](#allow--sensitive-resource-opt-in):
  a sensitive path carried back into the sandbox — by an allowlist entry, or by a
  mount of a parent directory (`~/.cargo` brings `~/.cargo/credentials`) — is
  still hidden unless the matching `allow` key is set. `inner run` warns when a
  profile expects otherwise.
- `-w`/`--workdir` still works normally; a workdir under `$HOME` is mounted
  read-write inside the isolated home. `inner run` **refuses** to start when the
  workdir *is* your home (or an ancestor): the read-write bind would put the
  whole host home back on top of the tmpfs.
- `inner verify` checks the result: the `home-isolated` check fails (HIGH) if
  `$HOME` is not the tmpfs the profile asked for.

Where does the agent CLI live? If the binary resolves to a path inside the
home directory and nothing re-exposes it, `inner run` warns before starting and
prints the `home_allow` entry to add — the failure inside the sandbox would
otherwise be an opaque `command not found`. Check with:

```console
$ command -v claude
/home/me/.local/bin/claude
$ readlink -f "$(command -v claude)"      # native installers use a symlink
/home/me/.local/share/claude/versions/1.2.3/claude
```

Both paths must be covered. `inner run --dry-run` prints the effective mode and
the allowlist, flagging entries that are missing on this host.

### Migrating an existing profile to `home = "isolated"` {#migrating-to-isolated-home}

Nothing changes for profiles you already have. `inner init` never overwrites an
existing file, so profiles installed before this release keep `home = "host-ro"`
(the default) and behave exactly as before. Only fresh installations get the new
built-in profiles.

**To adopt the new built-in agent profiles as-is**, overwrite the built-ins with
the versions embedded in the binary. This touches only files whose name matches a
built-in profile; your own profiles are left alone — but any local edit you made
to a built-in profile is lost, so diff first:

```console
$ cp -r ~/.config/inner/profiles ~/.config/inner/profiles.bak   # keep your edits
$ inner reset                                                   # re-install the built-ins
$ diff -ru ~/.config/inner/profiles.bak ~/.config/inner/profiles
```

**To convert a profile you maintain yourself**, do it in four steps:

1. **Find out what the run reads from your home.** Start from the entrypoint
   binary — it is the one thing that always has to be reachable:

   ```console
   $ readlink -f "$(command -v claude)"
   /home/me/.local/share/claude/versions/1.2.3/claude
   ```

   Anything installed under `~` that the run needs (runtimes, SDK caches, a
   toolchain pinned with `path_prepend`) is a candidate for `home_allow`.

2. **Add the mode and the allowlist:**

   ```toml
   [sandbox]
   home = "isolated"
   home_allow = [
     "~/.local/bin",
     "~/.local/share/claude",
     "~/.nvm",
   ]
   ```

3. **Replace what the tmpfs hides but the run still expects.** Two common ones:

   - `~/.gitconfig` — add a `[git]` section so `inner` injects a sanitized copy
     (identity kept, credential helpers stripped):

     ```toml
     [git]
     strip_sections = ["credential"]
     ```

   - project or data directories — mount them explicitly, read-write if the run
     writes to them:

     ```toml
     [mounts]
     "~/work/repo" = { dest = "~/work/repo", mode = "rw" }
     ```

4. **Verify before trusting it:**

   ```console
   $ inner run -p my-profile --dry-run     # effective mode, allowlist, bwrap argv
   $ inner verify -p my-profile            # home-isolated check must pass
   $ inner run -p my-profile -w ~/work/repo -- <a real task>
   ```

Common breakages and their fix:

| Symptom | Cause | Fix |
|---------|-------|-----|
| `command not found` for the agent | CLI installed under `~` | add its directory **and** its symlink target to `home_allow` (`inner run` warns about this before starting) |
| `Author identity unknown` on commit | `~/.gitconfig` hidden | add a `[git]` section (step 3) |
| Tool re-authenticates every run | credentials were being read from the host home | use the matching capability, or mount the credential file explicitly |
| `git push` asks for a password, `gpg` cannot sign | an existing `allow` key (`ssh-keys`, `gpg-keys`, …) is neutralised: the tmpfs removed the directory the key was un-hiding | add that path to `home_allow` — `inner run` warns about this by name |
| `inner run` aborts on the workdir | workdir is `$HOME` itself | pass `-w` with a directory below the home |

To roll back, set `home = "host-ro"` (or delete the two keys): the profile
returns to the previous behaviour with no other change.

### `network` — allowlist mode {#network-allowlist-mode}

`network = true` gives an agent the whole internet. That is the exfiltration
surface: anything the agent can read, it can send anywhere. `network_mode =
"allowlist"` replaces it with a list of destinations.

```toml
[sandbox]
network_mode  = "allowlist"
network_allow = ["github.com", "*.githubusercontent.com"]
```

| Mode | What the sandbox can reach |
|------|----------------------------|
| `"off"` | Nothing. Private, empty network namespace. |
| `"full"` | Everything the host can reach. Equivalent to `network = true`. |
| `"allowlist"` | Only the destinations below, and only over HTTP(S). |

`network = true` / `false` keeps working and maps to `"full"` / `"off"`. If a
profile and the base it extends disagree, whichever field the **child** declares
wins — writing `network = false` in a child always means no network, even when
the base set `network_mode`.

#### How it works

The sandbox gets `--unshare-net`, exactly like `network_mode = "off"`: no
interface but loopback, so no process inside can open a socket to any real
address. The kernel enforces that, not a policy check.

The one way out is a single Unix socket bind-mounted into the sandbox, where a
proxy running **on the host** enforces the list. `HTTP_PROXY` and friends are
set to point at it. DNS is resolved by the proxy, not by the sandbox, and the
proxy connects to the address it resolved — so a name cannot resolve to one
address during the check and another at connect time.

Anything that is not HTTP(S) fails closed: `git+ssh`, database drivers, custom
package registries. Tools that do a DNS lookup before their first request fail
at that lookup — `/etc/resolv.conf` exists inside the sandbox but resolves
nothing.

#### What goes in the list

| Entry | Matches |
|-------|---------|
| `example.com` | exactly that name, on ports 443 and 80 |
| `example.com:8443` | exactly that name, on exactly that port |
| `*.example.com` | any subdomain at any depth — **not** the apex, list it separately |
| `10.0.0.7` | an IP literal |

A bare entry authorising only 443 and 80 is deliberate: without it,
`network_allow = ["github.com"]` would also authorise an SSH connection to
`github.com:22`, which on a profile that also allows `ssh-keys` is a full push
channel.

Names must be ASCII. Internationalised (IDN) hostnames are rejected rather than
converted.

#### Groups: `@npm`, `@maven`, `@github`

Nobody remembers that `pip` also needs `files.pythonhosted.org`, or that a `go
get` from GitHub goes to `codeload.github.com`. An entry starting with `@` names
a curated group instead of a destination:

```toml
network_allow = ["@npm", "@github", "internal.example.com"]
```

| Group | Opens |
|-------|-------|
| `@npm` | `registry.npmjs.org`, `registry.yarnpkg.com` |
| `@maven` | `repo.maven.apache.org`, `repo1.maven.org` |
| `@github` | `github.com`, `api.github.com`, `codeload.github.com`, `*.githubusercontent.com` |

Groups work in `network_deny` too, and compose in the profile — which is the
point. There is no `@language-packages` bundle holding npm *and* Maven *and*
PyPI: a Java build has no reason to reach npm, so the profile that knows what it
builds picks the groups, one ecosystem at a time.

What a group **is not**: a shortcut past the prompt. `--dry-run` and the
consent prompt for a remote profile both show the expanded destinations with
`[group:npm]` next to each, never the group name alone. A `@` name that matches
no group is an error at load — an empty expansion would fail later as a
connection error that says nothing about the typo.

Two things groups deliberately leave out, so that opening one is not a surprise:
`@github` does not include `github-cloud.s3.amazonaws.com` (git-lfs objects) or
`ghcr.io`, and `@maven` covers Maven Central only, not the Gradle Plugin Portal.
Add those by hand when a run needs them. And a group grants ports 443 and 80
like any bare entry, so `@github` is not an SSH push channel.

#### Capabilities bring their own destinations

A profile that declares a capability inherits the destinations that tool needs,
and extends them:

```toml
capabilities = ["claude"]

[sandbox]
network_mode  = "allowlist"
network_allow = ["github.com"]     # added to what the claude capability brings
```

`inner run --dry-run` shows the effective list and where each entry came from:

```
network:     allowlist
  allow: api.anthropic.com [capability:claude]
  allow: claude.ai [capability:claude]
  allow: claude.com [capability:claude]
  allow: platform.claude.com [capability:claude]
  allow: downloads.claude.ai [capability:claude]
  allow: raw.githubusercontent.com [capability:claude]
  allow: mcp-proxy.anthropic.com [capability:claude]
  allow: *.frame.claudeusercontent.com [capability:claude]
  allow: code.claude.com [capability:claude]
  allow: http-intake.logs.us5.datadoghq.com [capability:claude]
  allow: browser-intake-us5-datadoghq.com [capability:claude]
  allow: github.com [profile]
```

The `claude` capability covers what a session does on its own: model traffic,
sign-in and token refresh, update checks, the changelog, claude.ai MCP
connectors, artifact reads, documentation lookups and its telemetry. Two
destinations from the vendor's own list are deliberately **not** included,
because one capability keyword should not hand the sandbox a general-purpose
host — list them yourself if the profile needs them:

| Destination | Needed for |
|-------------|------------|
| `storage.googleapis.com` | plugin metadata in `/plugin` (every Google Cloud Storage bucket lives behind this one name) |
| `registry.npmjs.org` | plugin installs, `npx`-launched MCP servers, npm self-update |

The layers only ever **add**. To remove something — a tool's telemetry endpoint,
say — use `network_deny`:

```toml
network_deny = ["*.datadoghq.com"]
```

A deny entry wins over any allow entry, and a bare host in `network_deny` covers
every port, not just 443 and 80. Denies are patterns too, so
`network_deny = ["*.internal.example.com"]` carves a hole out of an allowed
`*.example.com`.

Capabilities other than `claude` do not ship egress defaults yet: `inner`
reports which ones contribute nothing so you can list their domains yourself,
rather than leaving you with an unexplained connection error inside the sandbox.

#### What is always refused

Some destinations are refused no matter what the profile says, because the proxy
runs in the **host** network namespace — turning it on re-attaches an otherwise
fully isolated sandbox to the host's stack:

- **loopback** (`127.0.0.0/8`, `::1`) — every service on your localhost: a
  Docker API on `:2375`, a local model server, a dev server, a database;
- **private and link-local ranges** (`10/8`, `172.16/12`, `192.168/16`, ULA,
  `fe80::/10`) — your LAN: router, NAS, internal CI;
- **cloud metadata endpoints** (`169.254.169.254`, AWS IMDSv6) — instance
  credentials;
- **CGNAT / Tailscale** (`100.64/10`) and other non-global-unicast addresses.

Listing one of these in `network_allow` does not enable it.

#### What it does not do

The allowlist limits **where** the sandbox can connect, not **what** it sends
there. A profile that allows `github.com` can still push a secret to a gist.
Narrowing the list is the protection; there is no inspection of the traffic.

#### Migrating a profile

```diff
 [sandbox]
-network = true
+network_mode  = "allowlist"
+network_allow = ["github.com", "*.githubusercontent.com"]
```

Start from `--dry-run` to see what the capabilities already cover, run the
profile, and add what the tool turns out to need — blocked attempts are logged
to stderr naming the destination and the reason:

```
inner: network-allowlist: blocked www.example.org:443 (not in the allow list)
```

A destination is reported the first time it is refused and not again: a tool
that retries a blocked endpoint every few seconds would otherwise bury
everything else.

#### Refusals under a TUI

The proxy runs on the host and writes to the same terminal the sandboxed
process is drawing on. For a full-screen TUI (`[entrypoint] tui = true`) that
is a problem: it owns the screen, so a line arriving mid-frame is painted into
its output and stays there.

So when the entrypoint is a TUI **and** stderr is that terminal, refusals are
held until the session ends and printed together afterwards:

```
inner: network-allowlist: 2 destinations were refused while the session was running:
inner: network-allowlist: blocked downloads.claude.ai:443 (not in the allow list) (x3)
inner: network-allowlist: blocked www.example.org:443 (not in the allow list)
inner: network-allowlist: add what the tool needs to network_allow in the profile.
```

Same lines, same reasons, with the number of attempts — only after the terminal
is free. Redirect stderr (`inner run … 2>blocked.log`) and they are written as
they happen instead, since there is then nothing to corrupt. An interactive
shell entrypoint also gets them live: you are at a prompt, where the immediate
answer is the useful one.

### `publish` — reach a server in the sandbox from the host {#publish-host-ports}

With `network_mode = "off"` or `"allowlist"` the sandbox has its own network
namespace: a server listening on `127.0.0.1:8000` inside is a different
`127.0.0.1` from the host's, and the host cannot connect to it. `publish`
forwards host ports into the sandbox without giving up that namespace:

```toml
[sandbox]
network_mode = "allowlist"
publish      = ["18789"]          # 127.0.0.1:18789 on the host -> :18789 inside
```

| Entry | Host side | Sandbox side |
|-------|-----------|--------------|
| `"8080"` | `127.0.0.1:8080` | `127.0.0.1:8080` |
| `"8080:3000"` | `127.0.0.1:8080` | `127.0.0.1:3000` |
| `"127.0.0.1:8080"` | `127.0.0.1:8080` | `127.0.0.1:8080` |
| `"0.0.0.0:8080:3000"` | every interface, port 8080 | `127.0.0.1:3000` |
| `"[::1]:8080"` | `[::1]:8080` | `127.0.0.1:8080` |

`--publish` on `inner run` adds entries with the same syntax, and the entries
are unioned along `extends`.

**How it works.** `inner` listens on the host port before the sandbox starts —
a port that is already taken stops the run with an error naming it. Each
connection goes to a unix socket in a directory bind-mounted into the sandbox,
where the relay that wraps the entrypoint connects it to `127.0.0.1:PORT`
inside. A pathname unix socket is reached through the filesystem, so it crosses
the namespace boundary; nothing else does. The server inside must listen on
`127.0.0.1` (or `0.0.0.0`). A connection made before it is up is closed, the
same answer as a port nobody listens on.

**What it does not change.** It is ingress only: the sandbox gets no new
destination, and under `"allowlist"` the proxy still refuses everything not in
the list. The host side binds loopback unless the entry names another address;
a non-loopback address is a warning (other machines can then reach the
sandbox), and a profile downloaded from a URL cannot set one at all. The consent
prompt and `--dry-run` list every published port.

**Under `"full"`** the sandbox shares the host network, so its ports are
already reachable: the entries are ignored, with a warning. `inner verify`
does not open the host ports either, so it does not fail while a run of the
same profile holds them.

### `git_dir` — repository protection {#git-dir-repository-protection}

A writable workdir normally includes the repository's `.git` directory, and
several files in there make git **run programs**: hooks, `core.fsmonitor`,
`core.hooksPath`, `core.sshCommand`, filter and diff drivers, `!` aliases. The
sandboxed agent never runs them — **you** do, outside the sandbox, on your next
`git status` or `git commit`. A writable `.git` is therefore a way out of the
sandbox. `git_dir` decides how much of it the sandbox may write.

| Mode | Commit inside the sandbox | What is read-only |
|------|---------------------------|-------------------|
| `"protected"` (default) | yes | `config`, `hooks/`, `commondir`, `config.worktree`, the files `config` includes and a `core.hooksPath` that points into the workdir — for the repository, its linked worktrees and its submodules — plus every `.git` *file* (worktree and submodule pointers) |
| `"ro"` | no (`status`, `diff`, `log`, `blame` work) | the whole `.git` |
| `"rw"` | yes | nothing — **not recommended** |

```toml
[sandbox]
git_dir = "ro"   # the agent edits files; you review and commit outside
```

The protection applies to every writable mount (the workdir, `rw` entries in
`[mounts]`, `-m SRC:DEST:rw`) and to every repository inside it up to 8
directory levels deep, so a workdir that is a tree of projects
(`~/src/github.com/org/repo`) is covered too. The search does not follow
symbolic links and skips `node_modules` and container storage (a directory
holding `storage.lock` and `overlay-layers`, as podman's
`~/.local/share/containers/storage`: its repositories belong to image layers).
Each mount is searched on its own budget: one with more than 20000 directories
is not searched to the end, and the run starts with a warning naming it
(narrow the workdir, or use `git_dir = "ro"`).

A `[mounts]` entry with `git_scan = false` is not searched at all: use it for
a cache that holds no repository you run git in, such as Maven's local
repository, which easily exceeds the budget. The mount stays writable for the
protection's purposes, so a `core.hooksPath` or a config include that points
into it is still made read-only.

```toml
[mounts]
"~/.m2" = { dest = "~/.m2", mode = "rw", git_scan = false }
```

**Placeholders.** A file that does not exist cannot be made read-only: the
sandbox could simply create it. So `inner` creates a few placeholders on the
host before the sandbox starts:

- a missing `.git/hooks/` (or a missing `core.hooksPath` directory inside the
  workdir) — an empty directory, left in place, as `git init` would create;
- `.git/commondir` — a file containing `.`, which points the repository at
  itself (the same as having none). A `commondir` written by the sandbox
  would redirect git to a config and hooks of its choosing. The placeholder is
  removed when the last `inner` run using the repository exits; if `inner` is
  killed it stays behind, harmlessly — delete it by hand if you like.

`inner run --dry-run` lists every protected path and marks the placeholders.

**Linked worktrees.** With `-w` pointing at a `git worktree`, the gitdir lives
in the main repository, outside the workdir. In `protected` and `rw` mode
`inner` binds that gitdir writable at its own path so commits work, with the
same protection applied; in `ro` mode it stays read-only.

**What `protected` cannot prevent.** No mount can stop the sandbox from
creating a *new* repository somewhere in the workdir. Registered in the index
as a submodule (a gitlink), it makes your `git status` in the repository root
step into it and run its `core.fsmonitor`. The same happens if you run git
from inside a directory the agent created. Before running git on the host
after an agent session, check `git status` / `git diff --cached` for
unexpected submodules — or use `git_dir = "ro"`, which keeps the index
read-only. Separately, hooks you already have that run repository code
(husky, pre-commit, lint-staged) execute files the agent could edit: that is
the general rule *do not run what the sandbox wrote, outside the sandbox*.

Cases that cannot be protected — a `.git`, `hooks` or `config` that is a
symbolic link, a missing include target inside the workdir — are reported as
warnings when the run starts.

A `.git` file whose `gitdir:` target does not exist (a stray submodule pointer
shipped inside a Python wheel in `site-packages`, a worktree whose gitdir was
deleted) is not a repository: it is skipped with a warning. The `.git` file
itself is still bound read-only, and nothing is created at the missing target.

A profile downloaded from a URL cannot select `"rw"`: it is hardened to
`"protected"` (see [`inner run` from a URL](commands.md#profiles-downloaded-from-a-url)).

### Abstract unix sockets {#abstract-unix-sockets}

Abstract unix sockets (`@name` in `/proc/net/unix`) belong to the network
namespace, not to the filesystem, so no mount can hide them. A sandbox with
`network_mode = "full"` shares the host's network namespace and could connect
to all of them — the X server first of all (`@/tmp/.X11-unix/X0`), which lets
a client type into any window of your session, with or without
`clipboard = true`.

On Linux 6.12 and later (Landlock ABI 6) `inner` starts the entrypoint through
`inner __scope`, which applies a Landlock scope and then execs it: connections
to abstract sockets created outside the sandbox are refused, while TCP,
filesystem sockets (docker, podman, the bound D-Bus proxy) and the abstract
sockets the sandbox creates itself keep working — nested Podman included. The
other network modes need nothing: their network namespace is private.

The scope is not applied:

- with `allow = ["abstract-sockets"]`;
- when the claude capability passes an unfiltered session bus whose address is
  `unix:abstract=…`;
- with `clipboard = true` on X11: that profile already hands the X server over,
  and Xlib and xcb only fall back from the abstract socket to `/tmp/.X11-unix`
  when it is missing, not when it is refused;
- on older kernels — `inner doctor` warns, and the `inner verify` check
  "host abstract unix sockets not reachable" fails.

### `allow` — sensitive resource opt-in

By default `inner` blocks access to sensitive host resources. To grant access, list items in `allow`:

| Value | Resource unlocked |
|-------|-------------------|
| `ssh-keys` | `~/.ssh/` directory (read-only) |
| `git-credentials` | Git credential store / helpers |
| `gpg-keys` | GPG keyring |
| `docker-socket` | `/var/run/docker.sock` (Docker daemon socket), `/run/user/$UID/docker.sock` (rootless Docker), `~/.docker/desktop/docker.sock` (Docker Desktop) |
| `podman-socket` | `/run/user/$UID/podman/podman.sock` (Podman rootless socket, per-user path) |
| `nested-user-ns` | Unprivileged user namespaces inside sandbox (required for Podman) |
| `abstract-sockets` | The host's abstract unix sockets under `network_mode = "full"` (the X server, an abstract D-Bus address, …). Blocked by default on Linux 6.12+ — see [abstract unix sockets](#abstract-unix-sockets) |
| `netrc` | `~/.netrc` |
| `aws-credentials` | `~/.aws/` |
| `gcloud-credentials` | `~/.config/gcloud/` |
| `kube-config` | `~/.kube/` |
| `azure-credentials` | `~/.azure/` |
| `docker-config` | `~/.docker/config.json` (registry tokens) |
| `npmrc` | `~/.npmrc` |
| `pypirc` | `~/.pypirc` |
| `cargo-credentials` | `~/.cargo/credentials[.toml]` |
| `gh-config` | `~/.config/gh/` (GitHub CLI token) |
| `terraform-credentials` | `~/.terraform.d/` |
| `maven-settings` | `~/.m2/settings.xml`, `~/.m2/settings-security.xml` |
| `gradle-properties` | `~/.gradle/gradle.properties` |
| `helm-config` | `~/.config/helm/` |
| `pgpass` | `~/.pgpass` |
| `mysql-config` | `~/.my.cnf` |
| `password-store` | `~/.password-store/` |
| `keyrings` | `~/.local/share/keyrings/` |
| `onepassword-config` | `~/.config/op/` |
| `browser-profiles` | `~/.mozilla/`, `~/.config/{google-chrome,chromium,BraveSoftware,microsoft-edge,vivaldi,opera}/`, the same browsers as flatpak (`~/.var/app/…`) or snap (`~/snap/{firefox,chromium}`) (cookies, saved passwords) |
| `mail-profiles` | `~/.thunderbird/`, `~/.var/app/org.mozilla.Thunderbird/`, `~/snap/thunderbird/` |
| `git-credentials` | also `~/.config/git/credentials` (git's XDG credential store) |
| `containers-auth` | `~/.config/containers/auth.json`, `/run/user/$UID/containers/auth.json` (podman/buildah registry logins) |
| `vault-token` | `~/.vault-token` |
| `rclone-config` | `~/.config/rclone/rclone.conf` |
| `s3cfg` | `~/.s3cfg` |
| `age-keys` | `~/.config/sops/age/`, `~/.config/age/` |
| `pulumi-credentials` | `~/.pulumi/credentials.json` |
| `agent-credentials` | `~/.claude/.credentials.json`, `~/.gemini/oauth_creds.json`, `~/.local/share/opencode/auth.json`, `~/.config/cursor/auth.json` — the agents' own login tokens. A capability exempts the token it copies in on purpose (`claude`, `cursor`, `opencode`), so agent profiles keep working; every other profile, a plain shell included, no longer reads them |
| `session-bus` | `/run/user/$UID/bus` (the D-Bus session bus: through it the sandbox can ask `systemd --user` to start processes **outside** the sandbox, and read the keyring) |
| `systemd-user` | `/run/user/$UID/systemd/` (the systemd user manager's private socket — same power as above) |
| `ssh-agent` | `/run/user/$UID/{ssh-agent.socket,openssh_agent,gcr/ssh,keyring/ssh}` (ssh-agent sockets: sign with your keys without reading them) |
| `gpg-agent` | `/run/user/$UID/gnupg/` (gpg-agent sockets) |
| `chrome-browser` | Claude in Chrome: `/tmp/claude-mcp-browser-bridge-$USER/` read-write (the native host sockets the browser spawns) and, read-only, only the extension's install directory `<profile>/Extensions/fcoeoabgfenejglbffodgkkbkcdhcgfn` of each Chromium-based browser profile and the CLI's native messaging manifest. The rest of the profiles stays hidden. The agent drives your logged-in browser — see [Claude in Chrome](#claude-in-chrome) |

`keyrings` also covers `/run/user/$UID/keyring/control` (the gnome-keyring
control socket). `ssh-keys` implies `ssh-agent`, and `gpg-keys` implies
`gpg-agent`: a profile that already hands the sandbox the keys (to push over
ssh or sign commits) keeps reaching the agent as it did before these sockets
were hidden.

The runtime sockets under `/run/user/$UID` are hidden because neither the
read-only root bind nor a private network namespace stops `connect(2)` on a
Unix socket that lives on the filesystem. The built-in agent profiles already
mount a tmpfs over the whole `/run/user/$UID`; these entries protect the
profiles that do not (the `shell` profiles, and yours). A tool that genuinely
needs one of them inside the sandbox gets it back with the matching `allow`
key.

`~/.bash_history` and `~/.zsh_history` are hidden too and are **not**
declassifiable: nothing legitimately needs the host shell history inside a
sandbox. The same holds for the fish history and the REPL/database client
histories (`~/.python_history`, `~/.psql_history`, `~/.mysql_history`,
`~/.node_repl_history`), which record passwords typed in connection strings.

**Paths moved by the environment.** Tools that relocate their files through
an environment variable are hidden at the new place too, under the key of the
location it replaces (so the same `allow` key un-hides both). The variables are
read from the environment `inner` runs in:

| Variable | Hidden there (key) |
|---|---|
| `XDG_CONFIG_HOME`, `XDG_DATA_HOME` | every entry above under `~/.config` / `~/.local/share` |
| `GNUPGHOME` | the directory (`gpg-keys`) |
| `KUBECONFIG` (a list) | each file (`kube-config`) |
| `DOCKER_CONFIG`, `CARGO_HOME`, `GRADLE_USER_HOME` | `config.json`, `credentials[.toml]`, `gradle.properties` inside it |
| `PASSWORD_STORE_DIR`, `GH_CONFIG_DIR`, `CLOUDSDK_CONFIG`, `AZURE_CONFIG_DIR`, `HELM_CONFIG_HOME`, `PULUMI_HOME` | the directory, or the credential file inside it |
| `AWS_SHARED_CREDENTIALS_FILE`, `AWS_CONFIG_FILE`, `NPM_CONFIG_USERCONFIG`, `PGPASSFILE`, `VAULT_CONFIG_PATH`, `RCLONE_CONFIG`, `SOPS_AGE_KEY_FILE` | the file |
| `SSH_AUTH_SOCK` | the agent socket (`ssh-agent`), unless it is under `/tmp`, which the sandbox replaces anyway |

A variable that would hide `/` or the home itself (`GNUPGHOME=$HOME`) is
ignored. `inner verify` runs inside the sandbox, whose environment is cleared,
so it checks the fixed locations only.

The hide list is a denylist: it covers the paths listed above and nothing else.
A profile that does not need the host home should use
[`home = "isolated"`](#home-filesystem-model) instead — that is the allowlist
model, and it is what the built-in agent profiles use.

The two socket keys are distinct because they point to different paths: `docker-socket` covers the Docker daemon sockets (system, rootless and Docker Desktop — each one is root-equivalent on your files, since `docker run -v $HOME:/h` writes the host home), while `podman-socket` is the per-user Podman rootless socket. When `docker.sock` is a symlink to the Podman socket (so that the docker CLI talks to Podman), `allow = ["podman-socket"]` is enough: a hide rule never covers a path that resolves to a resource the profile allows.

> **Note on `DOCKER_HOST`:** unlocking `podman-socket` only bind-mounts the socket file into the sandbox. The `DOCKER_HOST` variable is **not** set automatically — you must add it explicitly in `[env]` so that Docker-compatible clients find the socket:
>
> ```toml
> [sandbox]
> allow = ["podman-socket", "nested-user-ns"]
>
> [env]
> set = { "DOCKER_HOST" = "unix:///run/user/${UID}/podman/podman.sock" }
> ```
>
> `inner` expands `${UID}` to the current user ID at runtime. The `claude-containers` and `shell-containers` contrib profiles already include this setup.

```toml
[sandbox]
network = true
allow = ["ssh-keys", "git-credentials"]
```

### Claude in Chrome {#claude-in-chrome}

The claude CLI talks to the Claude in Chrome extension through the native host
the browser spawns, which listens in `/tmp/claude-mcp-browser-bridge-$USER/`.
Before dialing it, the CLI checks that the extension is installed by looking
for its directory in a browser profile. Inside the sandbox both are hidden: `/tmp`
is a private tmpfs and the browser profiles are masked (`browser-profiles`), so
`/chrome` sees the browser but not the extension.

```toml
[sandbox]
allow = ["chrome-browser"]
```

puts back exactly what the CLI needs: the bridge directory (read-write), the
extension's install directory and the CLI's native messaging manifest
(`NativeMessagingHosts/com.anthropic.claude_code_browser_extension.json`, both
read-only), mounted on top of the `browser-profiles` mask. Without the manifest
the CLI takes every run for a first install and launches the browser from
inside the sandbox. Cookies, saved passwords and the rest of the profiles
stay hidden. `inner` creates the bridge directory (mode `0700`) when it is
missing, so the sandbox can start before the browser; an existing one that is
not a `0700` directory owned by you is refused.

This is a host privilege, not a file: the agent can open pages and act in your
real browser with your sessions. A profile downloaded from a URL never gets it.

### What `inner` refuses, and what it only warns about {#safety-checks}

Every `inner run` validates the effective configuration before building the
sandbox, and `inner profile validate` / `inner doctor` run the same checks
without starting anything. Two levels:

**Refused — the run does not start.** These configurations remove the guarantee
the sandbox exists to provide, and no message would be strong enough:

| Configuration | Why |
|---|---|
| A `rw` mount (or `-m SRC:/:rw`) with dest `/` | The whole host filesystem becomes writable from inside the sandbox |
| `-w /` | The workdir is bind-mounted read-write |
| A workdir, mount or `home_allow` entry covering `$HOME` while `home = "isolated"` | It is applied *after* the home tmpfs, restoring the host home and cancelling the isolation |
| An unknown `home` mode, an invalid `cgroup_manager`, a mount source that does not exist | A typo would otherwise produce a sandbox weaker than the profile claims |

**Warned — the run continues.** Legitimate in the right context, but never
silent, and each message names the fix:

| Configuration | What the message says |
|---|---|
| `rw` mount on a system directory (`/usr`, `/etc`, `/var`, …) | Host binaries and configuration become writable, and the changes outlive the run |
| `rw` mount or workdir covering `$HOME` (under `host-ro`) | Every dotfile becomes writable — a persistence vector. When the workdir came from the current directory rather than an explicit `-w`, `inner` also asks for confirmation |
| `allow` key neutralised by `home = "isolated"` | The resource was removed with the rest of the home, so the key grants nothing — add the path to `home_allow` or drop the key |
| Entrypoint binary inside the isolated home, not re-exposed | The sandbox would fail with `command not found`; the message prints the `home_allow` entry to add |
| `home_allow` without `home = "isolated"` | The list is inert and the whole home is readable |
| `home_allow` entry covering a hidden credential path | It stays hidden: `allow` is the only switch that declassifies a sensitive resource |
| `inherit_all = true` | The entire host environment — every exported secret — is handed to the sandbox; with `network = true` it can also leave the machine |
| `network = true` together with credential `allow` keys | The classic exfiltration setup: the sandbox can read those secrets and send them anywhere |
| `pid_namespace = false` | Host processes become visible and `/proc/<pid>/environ` readable, defeating the cleared environment |

`--dry-run` prints the same warnings plus the effective mounts, home mode,
allowlist and the exact bubblewrap command, without executing anything.

### `cgroup_manager` — rootless Podman inside the sandbox {#cgroup_manager-rootless-podman-inside-the-sandbox}

Rootless Podman defaults to `cgroup_manager = "systemd"`: to obtain a writable
cgroup v2 subtree it asks the user systemd manager, over D-Bus, to create a
transient scope (`StartTransientUnit`). That call cannot succeed inside an
`inner` sandbox: polkit identifies the D-Bus caller by resolving its PID
through `/proc` in the **host** PID namespace, while the sandbox has its own
(`--unshare-pid`). No local active session is found, `allow_active` does not
apply, and the call is denied with:

```
Access denied as the requested operation requires interactive authentication
```

So whenever `nested-user-ns` is in `allow`, `inner` generates a small
`containers.conf` fragment selecting `cgroupfs`, mounts it read-only at
`/tmp/inner/containers.conf` and exports `CONTAINERS_CONF_OVERRIDE`. Podman
**merges** that file on top of the regular configuration, so
`~/.config/containers/containers.conf` is left untouched and your interactive
host session keeps using `systemd` with working resource limits. It also
applies to Podman invocations made indirectly by other tools inside the
sandbox (for example a Maven native build with
`quarkus.native.container-build=true`).

With `cgroupfs` and no resource request Podman does not create a scope at all:
the container stays in the cgroup of its parent process. The only cost is that
per-container limits (`--memory`, `--cpus`, `--pids-limit`) are not
enforceable inside the sandbox — consistent with `inner` already skipping its
own `systemd-run` scope when `nested-user-ns` is active.

| Value | Effect |
|-------|--------|
| unset (default) | Inject the override with `cgroupfs` when `nested-user-ns` is allowed; do nothing otherwise |
| `"cgroupfs"` | Same as the default, stated explicitly |
| `"systemd"` | Do **not** inject anything — Podman keeps its own default. Only useful on a sandbox that shares the host PID namespace (`pid_namespace = false`) and can reach the user systemd socket |

A profile that sets `CONTAINERS_CONF_OVERRIDE` itself in `[env] set` always
wins: `inner` skips the generation entirely and does not override the variable.

```toml
[sandbox]
allow = ["podman-socket", "nested-user-ns"]
# cgroup_manager = "systemd"   # opt out of the injected override
```

### `[sandbox.limits]` — resource limits {#sandbox-limits-resource-limits}

Cap the CPU, memory, and process count available to the sandbox so that a
runaway agent (an infinite loop, a fork bomb, a memory leak) cannot saturate
your machine. Limits are enforced with a cgroup v2 scope via
`systemd-run --user --scope` — no root and no daemon configuration required.

```toml
[sandbox.limits]
memory = "4G"     # MemoryMax: hard memory cap
cpu    = "200%"   # CPUQuota: 200% = 2 full cores
pids   = 512      # TasksMax: max processes + threads
```

| Key | Type | Format | Maps to |
|-----|------|--------|---------|
| `memory` | string | positive integer + `M` or `G` (`"512M"`, `"4G"`) | systemd `MemoryMax` |
| `cpu` | string | systemd percentage (`"200%"`) **or** decimal cores (`"2.0"` → `200%`) | systemd `CPUQuota` |
| `pids` | int | positive integer | systemd `TasksMax` |

Any field you omit falls back to the next source in the [resolution
chain](#resource-limit-resolution). A field set to `0` / `""` counts as
"not set" and inherits; it does not mean "unlimited".

#### Resolution chain {#resource-limit-resolution}

The effective limit for each field (`memory`, `cpu`, `pids` are resolved
independently) is taken from the highest-priority source that sets it:

| Priority | Source | Where |
|----------|--------|-------|
| 1 (highest) | CLI flag | `--limit-memory`, `--limit-cpu`, `--limit-pids` |
| 2 | Profile | `[sandbox.limits]` in the profile TOML |
| 3 | Project config | `[default_limits]` in `.config/inner.toml` |
| 4 | User config | `[default_limits]` in `~/.config/inner/config.toml` |
| 5 (lowest) | Auto-detection | derived from host resources (see below) |

Because each field resolves independently, a profile that only sets `memory`
still inherits `cpu` and `pids` from your global `[default_limits]` (or from
auto-detection).

#### Auto-detection

When no source sets a field, `inner` derives a sensible default from the host:

| Field | Rule |
|-------|------|
| `memory` | **half** of total RAM (from `/proc/meminfo`), clamped to **[512M, 8G]**. Falls back to `2G` if `/proc/meminfo` is unavailable. |
| `cpu` | **50%** of logical CPUs (`runtime.NumCPU` × 50%), minimum `100%` (one full core). |
| `pids` | `512` (fixed conservative default). |

Examples of the memory rule: 8 GB RAM → `4G`; 16 GB → `8G` (capped);
4 GB → `2G`; 1 GB → `512M` (floor).

#### When limits are not applied

`inner` degrades gracefully and prints a warning (the run still proceeds
**without** limits) when:

- `systemd-run` is not installed, or
- there is no active systemd user session (no D-Bus socket under
  `$XDG_RUNTIME_DIR`), e.g. some minimal containers and CI runners, or
- the profile uses `allow = ["nested-user-ns"]` — wrapping in `systemd-run`
  would sever the user-namespace setup pipe, so limits are skipped for those
  profiles.

#### Inspecting the effective limits

The resolved limits are shown in both `--dry-run` and `inner config show`:

```bash
inner run -p claude-interactive --dry-run   # see the limits for this exact run
inner config show                           # see the resolved global+project defaults
```

See the `inner config show` command reference for the output format.

---

## `[mounts]`

Mount host paths into the sandbox. Keys are host paths, values are mount descriptors.

```toml
[mounts]
"~/projects/myapp" = { dest = "~/projects/myapp",               mode = "rw" }
"~/shared/data"    = { dest = "${workspaces_path}/data",        mode = "ro" }
"/run/user/$UID"   = { dest = "/run/user/$UID",                 mode = "tmpfs" }
```

A destination must exist on the host unless it is created for you — see
[`dest` path requirements](#dest-path-requirements).

| Key in value | Type | Description |
|------|------|-------------|
| `dest` | string | Destination path inside the sandbox |
| `mode` | string | `ro` (read-only), `rw` (read-write), `safe-rw` (copy-on-run, see below), or `tmpfs` (in-memory filesystem) |
| `git_scan` | bool | `true`: the [git protection](#git-dir-repository-protection) searches a writable mount for repositories. `false` for a cache such as `~/.m2` that holds no repository you run git in |

Source paths (keys) support `~` expansion, `$VAR`/`${VAR}` environment variable substitution, and the `${workdir}` token described below.

The `--workdir` flag at runtime is a shorthand for adding a `rw` mount of PATH at the same path inside the sandbox (e.g. `-w ~/my-project` mounts `~/my-project` → `~/my-project`).

### `safe-rw` — copy-on-run {#safe-rw}

When `mode = "safe-rw"`, `inner` copies the source directory to a temporary directory before the sandbox starts, binds the copy as `rw`, then deletes the temporary directory when the sandbox exits. The original source is never mounted and is never modified.

```toml
[mounts]
"~/projects/myapp" = { dest = "~/projects/myapp", mode = "safe-rw" }
```

Use this when you want an agent to have full write access to a directory without risking changes to the host copy. It is the generic equivalent of what the built-in `claude` capability does automatically for `~/.claude`.

> **Note:** The validator requires the source to exist on the host at validation time (so the copy can succeed at run time). Missing sources produce a validation error.

---

### Portable source paths (`${workdir}`) {#portable-source-paths-workdir}

When a profile lives inside a project's `.config/inner/profiles/` directory, hard-coding the host source path ties the profile to a specific machine. Use the `${workdir}` token in the mount source to refer portably to the directory from which `inner` is invoked (i.e. the project root that contains `.config/inner/`):

```toml
# .config/inner/profiles/my-project.toml
[mounts]
"${workdir}" = { dest = "~/projects/myapp", mode = "rw" }
```

On any machine, `${workdir}` expands to the cwd at the time `inner run` is called — no per-developer edits needed.

The token can also appear as part of a longer path:

```toml
"${workdir}/src" = { dest = "${workspaces_path}/src", mode = "rw" }
```

> **Note:** `${workdir}` is only meaningful in mount **source** (key) paths. It is not expanded in `dest` fields or elsewhere — use `${workspaces_path}` for dest-side indirection.

### `dest` path requirements

`inner` uses `--ro-bind / /` to bind the host root into the sandbox as read-only. This is the **deny-by-default** security model: the entire host filesystem is visible but immutable; only the paths you explicitly mount are writable. A consequence is that every mount destination must exist as a directory on the host before `bwrap` starts — it cannot create new directories inside a read-only root.

| `dest` form | Host requirement |
|-------------|-----------------|
| Path that already exists on the host (e.g. `~/projects`) | No action needed — bwrap binds over it directly |
| Path that does not yet exist on the host | Must be pre-created; use the `${workspaces_path}` token (see below) |
| Path under `$HOME` with `home = "isolated"` | No action needed — the home is a tmpfs, and bwrap creates the mount point inside it (unless the path lies under a `home_allow` entry, which is a read-only bind of the host directory) |

`inner profile validate` (and `inner run`) checks that every other `dest` exists on the host before launching `bwrap`. A missing dest produces a clear error:

```
profile [error] mount dest "/nonexistent/path" does not exist on host (expanded: "/nonexistent/path")
```

Dests that use the `${workspaces_path}` token are exempt — `inner` creates them automatically (see [Workspace directories](#workspace-directories-workspaces_path)).

### Workspace directories (`${workspaces_path}`) {#workspace-directories-workspaces_path}

When a mount destination does not exist on the host, use the `${workspaces_path}` token in `dest`. `inner` will pre-create the directory before running `bwrap` and remove it (if empty) after the sandbox exits.

```toml
# ~/.config/inner/config.toml
workspaces_path = "~/.config/inner/workspaces"
```

```toml
# profile.toml
[mounts]
"~/projects/myapp" = { dest = "${workspaces_path}/myapp", mode = "rw" }
```

At runtime `inner` resolves `${workspaces_path}` → `~/.config/inner/workspaces` and runs `mkdir -p ~/.config/inner/workspaces/myapp` before launching `bwrap`.

**`dest` can be any path under `workspaces_path`**, including nested subdirectories — `inner` uses `os.MkdirAll` so intermediate directories are created automatically. The only requirement is that `workspaces_path` itself already exists on the host.

```toml
# All of these are valid:
"~/src/a" = { dest = "${workspaces_path}/a",       mode = "rw" }
"~/src/b" = { dest = "${workspaces_path}/foo/bar",  mode = "rw" }
"~/src/c" = { dest = "${workspaces_path}/x/y/z",    mode = "rw" }
```

> **Note:** the `${workspaces_path}` token is expanded in mount `dest` fields, in `entrypoint.workdir`, and in alias values. It is not expanded in mount source (key) paths — use `${workdir}` there instead.

#### `workspaces_path` precedence

The effective `workspaces_path` is resolved in this order (highest priority first):

1. **Profile** `workspaces_path` field — overrides everything for that specific profile
2. **Local config** `workspaces_path` (`.config/inner.toml` in the current working directory)
3. **Global config** `workspaces_path` (`~/.config/inner/config.toml`)

This lets you set a default in `~/.config/inner/config.toml`, override it per-project in `.config/inner.toml`, and further override it in a specific profile when needed.

```toml
# ~/.config/inner/config.toml  (global default)
workspaces_path = "~/.config/inner/workspaces"
```

```toml
# /my-project/.config/inner.toml  (per-project override)
workspaces_path = "/my-project/.workspaces"
```

```toml
# /my-project/.config/inner/profiles/custom.toml  (per-profile override)
workspaces_path = "/tmp/custom-workspaces"
```

#### Concurrent run protection

`inner` writes a lock file (`.inner-<pid>.lock`) into `workspaces_path` for the duration of each run. If two `inner` invocations attempt to use the same workspace directory simultaneously, the second one fails with an error listing which process holds the lock. Stale lock files (from crashed runs) are detected via PID liveness check and removed automatically on the next run.

---

## `[env]`

Controls environment variable inheritance and injection.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `inherit_all` | bool | `false` | Inherit the full host environment (opt-in; leaks secrets) |
| `inherit` | list | `[]` | Variables to pass through from the host |
| `set` | table | `{}` | Variables to set explicitly in the sandbox |
| `path_prepend` | list | `[]` | Directories to prepend to `PATH` inside the sandbox, in order (first entry = highest priority) |

```toml
[env]
inherit  = ["TERM", "LANG", "HOME", "USER"]
set      = { "CI" = "true", "LOG_LEVEL" = "debug" }
```

The host environment is cleared by default. Set `inherit_all = true` to inherit all host variables (not recommended — leaks secrets such as `AWS_*`, `GITHUB_TOKEN`, `SSH_AUTH_SOCK`). Use `inherit` to selectively pass through individual variables.

`inherit` only forwards variables that are actually set on the host; a variable named in `inherit` but unset on the host is left unset inside the sandbox rather than forwarded as an empty string.

> **Note:** the legacy `clearenv` TOML key is accepted for backward compatibility but has no effect; clearing is always the default.

### Values are expanded against the host environment

`set` values and `path_prepend` entries are expanded the same way as mount paths: `~` (leading), `$VAR` / `${VAR}` (resolved against the host process environment), and `$UID` / `${UID}` (always the current numeric UID). A reference to a host variable that is not defined expands to an empty string; `inner profile validate` warns when this happens in `set`. The `-e`/`--env` CLI flag applies the same expansion to its `KEY=VAL` arguments.

### `path_prepend` — pinning a specific toolchain version

Use `path_prepend` to make `java`, `node`, or any other command resolve to one specific installation, without having to know or repeat the rest of `PATH`:

```toml
[env]
inherit      = ["HOME", "USER", "TERM", "LANG", "SHELL", "PATH"]
path_prepend = ["/opt/jdk/jdk-21/bin"]
set          = { JAVA_HOME = "/opt/jdk/jdk-21" }
```

`command -v java` inside the sandbox now resolves to `/opt/jdk/jdk-21/bin/java`, while the rest of the inherited `PATH` is preserved after it. `path_prepend` composes with `extends`: a child profile's entries are prepended before the base profile's (see the merge semantics table above), and a `[noop]` shim dir — if the profile uses one — always takes precedence over both.

### Combining multiple toolchains

Different runtimes (Java, Node, …) don't conflict on `PATH`: list multiple directories in `path_prepend` and each command resolves to its own installation — see [Pinning Multiple Runtimes](examples.md#pinning-multiple-runtimes) for a worked Java + Node example. A real conflict only exists between two versions of the *same* runtime, and is a build-tool concern (Maven/Gradle toolchains, `.nvmrc`), not a sandbox one.

`extends` accepts a single base profile name or path (`Profile.Extends` is a `string`, not a list), so there is currently no way to compose two independently pinned-toolchain profiles (e.g. `java-21` and `node-22`) by extending both at once. Combining toolchains today means writing one profile that declares everything it needs directly, using the individual pinned profiles as a reference for what each one requires.

---

## `[git]`

Sanitize the git configuration injected into the sandbox.

The sandbox gets, as its global git config, a sanitized copy of the host's: `~/.config/git/config` (or `$XDG_CONFIG_HOME/git/config`) followed by `~/.gitconfig`, the order git reads them in. Includes are resolved on the host so the rules below reach them too: `[include]` files are inlined, and the target of each `[includeIf]` is copied, sanitized, next to the main file, with the condition left as it is.

| Key | Type | Description |
|-----|------|-------------|
| `strip_sections` | list | Remove entire sections from the global git config and its includes (e.g. `["credential"]`) |
| `overrides` | table | Override individual git config keys inside the sandbox |

```toml
[git]
strip_sections = ["credential", "url"]
overrides      = { "push.default" = "nothing" }
```

`push.default = "nothing"` is a useful default to prevent accidental pushes from an agent session.

Keys are spelled as `git config` spells them: `section.key`, or `section.subsection.key` where the subsection is everything between the first and the last dot. So `"url.https://github.com/.insteadOf"` writes `[url "https://github.com/"]`, and `"remote.origin.url"` changes `[remote "origin"]` only. An override replaces every value the key had in that section. `strip_sections` accepts the same spellings: `"credential"` drops every `[credential …]` section, `"credential.helper"` drops the key from all of them, `"credential.https://github.com.helper"` only from that one. A key that is not in one of these forms is ignored, and `inner profile validate` warns about it.

---

## `[entrypoint]`

Defines what runs inside the sandbox.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `cmd` | string | `$SHELL` | Binary to execute |
| `args` | list | `[]` | Arguments passed to `cmd` |
| `interactive` | bool | `false` | Connect the sandbox to the terminal (stdin, raw mode for TUIs). `false` runs it non-interactively, with its output optionally logged |
| `tui` | bool | `false` | Mark as a TUI app that probes terminal capabilities at startup (see below) |
| `cursor_fix` | string | `""` | Cursor-repair strategy after a TUI app exits (see below) |
| `workdir` | string | `""` | Default working directory inside the sandbox. Supports `~` and `${workspaces_path}`. Overridable with `--workdir`/`-w` at runtime; falls back to the caller's cwd if unset. |
| `history` | list | `[]` | Commands pre-loaded into the shell history. Recall them with the up-arrow key immediately after entering the sandbox. Currently supported for interactive bash sessions; silently ignored for other shells. |

```toml
[entrypoint]
cmd         = "claude"
args        = ["--dangerously-skip-permissions"]
interactive = false
```

Arguments appended via `--` on the command line, or via `--arg`, are added after `args`.

### `history` — pre-populated shell history

Use `history` to pre-load a list of commands into the shell history so users can recall them immediately with the up-arrow key:

```toml
[entrypoint]
cmd         = "/bin/bash"
interactive = true
history     = [
  "git status",
  "mvn clean install -DskipTests",
  "claude --dangerously-skip-permissions",
]
```

Commands are injected oldest-first, so the **last entry in the list sits at the top of the history stack** and is recalled first with up-arrow. The feature is currently implemented for interactive bash sessions; it is silently ignored for other shells.

### `tui` — terminal initialisation

Some applications (claude, gemini) are built on runtimes like Node.js/libuv that send terminal capability queries (`DA`, `XTVERSION`, etc.) during module initialisation, **before** the app calls `setRawMode` itself. In the default cooked terminal mode the kernel's TTY line discipline buffers those responses until a newline arrives; the subsequent `TCSAFLUSH` that the app issues when it takes over the terminal discards the buffer, and the app hangs waiting for a reply that never comes.

Setting `tui = true` tells the launcher to put the host terminal in raw mode **before** the child starts, so those early queries are answered immediately.

Plain interactive shells (`bash`, `zsh`) must **not** set this: they configure the terminal themselves via readline, and pre-raw mode breaks bracketed-paste echo.

### `cursor_fix` — cursor repair after TUI exit

When a TUI application (e.g. claude) is interrupted with CTRL+C it may leave the cursor in the middle of its rendered area instead of moving it below. The `cursor_fix` field selects a repair strategy:

| Value | Effect |
|-------|--------|
| `""` (default) | No repair — cursor position is unchanged after exit |
| `"newlines"` | Prints `\r\n\r\n\r\n` after inner's child process exits. Suitable when the entrypoint **is** the TUI app but `tui = true` is not used (rare). |
| `"shell"` | For bash/zsh entrypoints that **run** TUI children interactively. Does two things: injects a `PROMPT_COMMAND` into the sandbox so bash moves the cursor and clears stale TUI content before each prompt; and prints `\r\n` after the shell itself exits. |

**Use `cursor_fix = "shell"` when the entrypoint is a shell (bash/zsh) and the user will launch TUI apps inside it.** This is the value used by the `shell-with-claude` contrib profile.

```toml
[entrypoint]
cmd        = "/bin/bash"
interactive = true
tui        = false        # bash manages the terminal itself
cursor_fix = "shell"      # fix cursor after claude (or any TUI child) exits
```

The `PROMPT_COMMAND` injection prepends `printf '\r\n\033[J'` to any existing `PROMPT_COMMAND` value — it resets the cursor to column 0, moves down one line, and clears any stale TUI content below. User-defined `PROMPT_COMMAND` entries set via `[env.set]` are preserved.

**Note:** `cursor_fix` and `tui` address different problems and can coexist, but for plain shell entrypoints only `cursor_fix = "shell"` is needed — do **not** set `tui = true` for bash/zsh.

---

## `[output]`

Controls logging and runtime behavior.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `summary` | bool | `false` | Accepted for compatibility, no effect: every run now gets a record, see [`inner log`](commands.md#inner-log) |
| `log` | string | `""` (the config's `log_dir`, if set) | Directory where the output of a non-interactive run is logged. With neither this nor `log_dir` set, the output is not logged (the run record still is) |
| `timeout_seconds` | int | `0` | Kill sandbox after N seconds (`0` = no limit) |

---

## `[noop]`

Shim binaries inside the sandbox to block or redirect commands.

| Key | Type | Description |
|-----|------|-------------|
| `block` | list | Commands that exit 1 with an error message |
| `rewrite` | table | Commands that delegate to a replacement binary |

```toml
[noop]
block   = ["apt-get", "apt", "yum", "dnf", "brew", "pacman", "yay"]
rewrite = { "docker" = "podman", "docker-compose" = "podman-compose" }
```

Shims are generated as shell scripts placed on `$PATH` inside the sandbox, so they transparently intercept calls by name.

A `block` shim is also bind-mounted over the real binary wherever it exists — in
every directory of the sandbox `PATH` and in `/usr/local/sbin`, `/usr/local/bin`,
`/usr/sbin`, `/usr/bin`, `/sbin`, `/bin`, with symlinks resolved — so calling it
by path (`/usr/bin/rm`, `/bin/rm`) hits the shim too. `rewrite` shims stay
`PATH`-only: the real binary is what they hand over to.

Two binaries are left alone, with a warning at every run:

- a binary also reachable under a name that is not blocked: a multi-call binary
  (busybox, single-binary coreutils) or an `/etc/alternatives` target
  (`vi` → `vim.basic`, which `vim` also runs). Shadowing it would block the
  other commands too. When every other name is blocked as well (`yum` and `dnf`
  → `dnf-3`), it is shadowed;
- the shims' own interpreter, `/bin/sh` (e.g. `block = ["dash"]` on Debian).

`block` is a guard against mistakes, not an exec policy: a sandboxed process
that copies the binary elsewhere (say to `/tmp`) can still run the copy, and a
`PATH` entry that exists only as the destination of a profile mount is not
covered. Closing those takes exec control (Landlock or seccomp), not mounts.

---

## `[verify.custom]`

Define additional security checks run by `inner verify`.

```toml
[verify.custom]
checks = [
  { name = "no-aws-creds",  cmd = "test ! -f /root/.aws/credentials", severity = "critical" },
  { name = "no-kubeconfig", cmd = "test ! -f /root/.kube/config",     severity = "high"     },
]
```

| Field | Values | Description |
|-------|--------|-------------|
| `name` | string | Human-readable check identifier |
| `cmd` | string | Shell command run inside the sandbox; exit 0 = pass |
| `severity` | `critical` \| `high` \| `medium` | How failures are reported; any other value, `info` included, counts as `medium` |

Custom checks run one after the other, in the order listed, concurrently with
the built-in checks. The report order is fixed: built-in checks first, custom
checks last.

---

## Capabilities {#capabilities}

A **capability** is a named integration that injects preconfigured mounts at runtime. Instead of listing the required host paths manually in `[mounts]`, a profile just declares which capabilities it needs:

```toml
capabilities = ["claude"]
```

`inner` resolves the capability at startup, copies the relevant directories to sandboxed temporary locations, and binds them as `rw` mounts — all without any explicit `[mounts]` entries.

### Known capabilities

| Name | What it injects |
|------|----------------|
| `claude` | `~/.claude` (sanitized clone) and `~/.claude.json` (copy, if present, without its `mcpServers` and without the `projects` entries unrelated to the workdir). Runs `claude auth status` on the host before copying credentials to unlock the OS credential store and refresh any expired OAuth token. |
| `gemini` | `~/.gemini` (sanitized clone with `settings.json` only) |
| `cursor` | `~/.cursor` (sanitized clone) and `~/.config/cursor` (sanitized clone) |
| `opencode` | `~/.config/opencode` (sanitized clone with config only) and `~/.local/share/opencode` (sanitized clone with `auth.json` only) |

Capabilities compose with `extends`: if a base profile declares `capabilities = ["claude"]` every child profile inherits it automatically (union merge, no duplicates).

### Inspecting a capability

```bash
inner profile show claude-interactive --explain
```

The `--explain` flag appends a `── network ───` section (the effective network model, and in `allowlist` mode every destination with the layer that contributed it) followed by a `── capability: <name> ───` section per capability, listing the mounts injected, any pre-run actions (e.g. token refresh), and notes about the capability's behaviour. A capability's egress defaults are the reason the two belong in the same output: they are added to the allow list without appearing anywhere in the profile file.

### Validator checks

- Unknown capability names are a **validation error**.
- If a capability's primary host directory does not exist (e.g. `~/.claude` is absent), `inner profile validate` emits a **warning** — the run-time handler will produce a clearer error when it actually needs the directory.
- Declaring a capability **and** an explicit mount whose `dest` overlaps with one of the capability's injected destinations is a **validation error** (would cause a double-bind in bwrap).

---

## Claude Code sandbox (`~/.claude`)

The agent profiles (`claude-interactive`, `claude-one-shot`) activate the `claude` capability:

```toml
capabilities = ["claude"]
```

At runtime, `inner` **creates a sanitized temporary clone** of `~/.claude` and binds that into the sandbox. The real `~/.claude` is never mounted and is never modified by the agent.

### What the clone contains

| Path | Source | Why |
|------|--------|-----|
| `.credentials.json` | copied from `~/.claude` | Required — auth token for Anthropic API |
| `settings.json` | copied from `~/.claude`, stripped | Optional — user preferences (theme, model, …); `mcpServers` and `enabledPlugins` keys are removed to prevent MCP servers from being spawned inside the sandbox, where they would hang |
| `skills/` | copied from `~/.claude` | Optional — user-defined skill definitions |
| `sessions/`, `cache/`, `projects/`, `tasks/`, `history/`, … | created empty | Fresh state for this run |

The files are **copied** from the originals before the sandbox starts, so the originals
remain untouched even if the agent writes to its own copies.

### Credential store unlock and token refresh

Before copying `.credentials.json` into the sandbox, `inner` always runs `claude auth status` on the host. This step serves two purposes:

1. **OS credential store unlock.** On Linux and macOS, Claude may keep its OAuth token in the OS native credential store (Keychain on macOS; on Linux Claude Code uses `.credentials.json`, and this step is harmless). If the store is locked when the sandbox process starts, Claude cannot read its credentials even though `.credentials.json` is present. Running `claude auth status` on the host — before the sandbox is created — prompts the OS to unlock the store so the token is accessible.

2. **Token refresh.** If the stored OAuth token is expired, Claude's startup sequence refreshes it silently during the `auth status` call, ensuring the freshest token is captured in the sandbox copy.

`inner` then checks whether the token in `.credentials.json` is still expired after the unlock attempt. If so, it aborts with an actionable error instead of launching a sandbox that would immediately receive a 401:

```
Claude OAuth token is expired and could not be refreshed automatically.
Run 'claude' on the host machine to renew it, then relaunch inner.
```

To manually renew the token, run `claude auth login` on the host. If the OAuth **refresh token** is still valid, Claude will refresh silently without opening a browser; otherwise the full browser-based login flow runs.

### Session bus (off by default)

The claude capability gives the sandbox **no** D-Bus session bus. Claude Code
on Linux keeps its OAuth token in `~/.claude/.credentials.json` (the sandbox
gets a copy of it) and does not use the OS keyring, so it does not need one.
The bus would be a hole: through `org.freedesktop.secrets` the sandbox can read
**every** item of an unlocked keyring (the `gh` token, browser "Safe Storage"
keys, saved passwords, …), and the whole bus carries `org.freedesktop.systemd1`,
which starts processes in your systemd user instance — outside the sandbox.

Two explicit opt-ins exist, for tools inside the sandbox that do need the
keyring:

- `allow = ["keyrings"]`: when
  [`xdg-dbus-proxy`](https://github.com/flatpak/xdg-dbus-proxy) is installed
  (it ships with flatpak; the package is `xdg-dbus-proxy` on most
  distributions), `inner` starts it on the host for the length of the run,
  filtered to `org.freedesktop.secrets`, and points the sandbox's
  `DBUS_SESSION_BUS_ADDRESS` at the proxy socket (`/tmp/inner-dbus/bus`). The
  real bus socket stays hidden. The filter is per service, not per secret:
  every item of an unlocked keyring is readable. If `xdg-dbus-proxy` is
  missing or fails to start, the sandbox gets no bus and `inner` prints a
  warning.
- `allow = ["session-bus"]`: the whole, unfiltered bus.

### Cross-session messaging socket

Claude Code opens a Unix socket for its cross-session messaging (talking to other
Claude sessions on the same machine). Before binding it, the CLI walks **every
component** of the socket path — by default `/tmp/cc-socks-<uid>` — and requires
each one to be owned by the user or by root. Inside the sandbox that walk reaches
`/`, which is the host root bind-mounted into an unprivileged user namespace where
host uid 0 is not mapped: it shows up as `65534` (`nobody`) and the check fails:

```
Cross-session messaging is off: its socket directory could not be set up:
'/' is not owned by you or root (owner 65534:65534, mode 0755)
```

Environment variables do not help here: `XDG_RUNTIME_DIR` and `CLAUDE_CODE_TMPDIR`
only move the leaf directory, and every absolute path still has `/` as a component.

So when the entrypoint is `claude`, `inner` passes the path explicitly:

```
claude --messaging-socket-path /tmp/inner-claude-messaging/cc.sock …
```

With an explicit path the CLI takes a different branch: it stops walking at the
first ancestor that exists — `/tmp`, a tmpfs created by bwrap and owned by the
sandbox user — and creates the socket directory itself with mode `0700`. `/` is
never inspected and the warning disappears.

The socket lives on the sandbox tmpfs, so messaging stays confined to the sandbox
and dies with it: **no channel is opened towards Claude sessions running on the
host**, which is the isolation the sandbox exists to provide.

The CLI validates an explicit path eagerly and does not fall back to a warning if
it is unusable, so the directory must never pre-exist with the wrong owner or mode.
`/tmp` is a fresh tmpfs on every run, so nothing survives there between runs; a
profile that mounts something over `/tmp/inner-claude-messaging` must pass its own
`--messaging-socket-path`.

A profile that sets `--messaging-socket-path` itself keeps its own value.

Profiles whose entrypoint is not claude (`shell-with-claude`, and any profile that
declares `capabilities = ["claude"]` and starts a shell) cannot get the flag on the
entrypoint — it would go to `bash`. There the capability installs a `claude` shim in
the shim directory instead, which the isolator mounts at `/tmp/inner-shims` and
prepends to `PATH`:

The shim is a small `/bin/sh` script that execs the real binary with
`--messaging-socket-path /tmp/inner-claude-messaging/cc.sock` prepended to the
arguments it was given. Two details matter:

- the path to the real binary is single-quoted, so an install under a directory
  containing a space or a shell metacharacter is still reached;
- the arguments are scanned one at a time, so the flag is added unless it was
  passed as its own argument — the flag *name* appearing inside a value, as in
  `claude -p "what does --messaging-socket-path do"`, does not suppress it.

Being on `PATH`, it covers every way claude is started inside the sandbox — an
interactive shell, a script, a non-bash shell. An explicit `--messaging-socket-path`
is left alone, and the real binary can still be called by its absolute path to
bypass the shim entirely.

The path to the real binary is resolved on the host with the host `PATH`. A profile
that already covers `claude` through [`[noop]`](#noop) — `block` or `rewrite` —
keeps its own shim: the capability does not override it.

One side effect is worth knowing: the shim directory is prepended to the sandbox
`PATH`, so `claude` becomes callable by name even in a profile whose own `PATH`
(`[env] set PATH`, or the conservative default a profile that does not inherit
`PATH` gets) does not contain the directory the binary lives in. This is not a
widening of what the sandbox can reach — the binary is already visible through the
read-only root bind, and could always be called by its absolute path — only of how
it can be spelled. A profile that wants `claude` unreachable should block it
through `[noop.block]`.

### Lifecycle

```
inner run -p claude-interactive
  └─ applyClaude()
       ├─ claude auth status   (host; unlocks OS credential store, refreshes token)
       ├─ inject --messaging-socket-path /tmp/inner-claude-messaging/cc.sock (claude entrypoints;
       │    other entrypoints get a claude shim on PATH instead)
       ├─ prepareClaude()
       │    ├─ create /tmp/inner-claude-XXXXXX/
       │    ├─ copy .credentials.json  (from ~/.claude)
       │    ├─ copy settings.json      (from ~/.claude, if present)
       │    ├─ copy skills/            (from ~/.claude, if present)
       │    └─ mkdir sessions/ cache/ projects/ tasks/ …  (empty)
       └─ copy ~/.claude.json -> /tmp/inner-claudejson-XXXXXX  (if present; MCP servers and other projects dropped)
  └─ mount /tmp/inner-claude-XXXXXX    -> ~/.claude      inside sandbox
  └─ mount /tmp/inner-claudejson-XXXXXX -> ~/.claude.json inside sandbox
  └─ [agent runs, writes sessions/tasks/cache to the clone]
  └─ sandbox exits -> rm -rf /tmp/inner-claude-XXXXXX
     ~/.claude on the host is untouched
```

### Consequences

- The agent **can authenticate** (credentials are present in the clone).
- The agent **cannot read** previous sessions, history, or project state from the host.
- Any session data or tasks the agent writes **disappear** when the sandbox exits.
- The host `~/.claude` stays **pristine** regardless of what the agent does.

If you need session data to persist across runs, copy the relevant files out of the
sandbox before it exits, or review captured output with `inner log show`.

---

## Gemini CLI sandbox (`~/.gemini`)

The `gemini-interactive` profile activates the `gemini` capability:

```toml
capabilities = ["gemini"]
```

Like `claude`, at runtime `inner` **creates a sanitized temporary clone** of `~/.gemini` and binds that into the sandbox. The real `~/.gemini` is never mounted.

### Authentication

Gemini CLI authenticates via the `GEMINI_API_KEY` environment variable, which is
inherited from the host through `env.inherit`. No credentials file needs to be copied.

### What the clone contains

| Path | Source | Why |
|------|--------|-----|
| `settings.json` | copied from `~/.gemini` | Optional — user preferences |
| (everything else) | empty | Fresh state for this run |

### Lifecycle

```
inner run -p gemini-interactive
  └─ prepareGemini()
       ├─ create /tmp/inner-gemini-XXXXXX/
       └─ copy settings.json  (from ~/.gemini, if present)
  └─ mount /tmp/inner-gemini-XXXXXX -> ~/.gemini inside sandbox
  └─ [agent runs, writes to the clone]
  └─ sandbox exits -> rm -rf /tmp/inner-gemini-XXXXXX
     ~/.gemini on the host is untouched
```

### Consequences

- The agent **can authenticate** (via `GEMINI_API_KEY` env var).
- The agent **cannot read** previous sessions or history from the host.
- Any data the agent writes **disappears** when the sandbox exits.
- The host `~/.gemini` stays **pristine** regardless of what the agent does.

---

## OpenCode sandbox (`~/.config/opencode`, `~/.local/share/opencode`)

The `opencode` profile activates the `opencode` capability:

```toml
capabilities = ["opencode"]
```

OpenCode splits its state across two XDG directories: configuration lives in
`~/.config/opencode`, while the auth token and per-session data (storage, logs,
project state) live in `~/.local/share/opencode`. Like `claude` and `cursor`,
`inner` **creates a sanitized temporary clone** of each at runtime and binds the
clones into the sandbox. The real directories are never mounted.

> The sandbox profile does not inherit `XDG_CONFIG_HOME` / `XDG_DATA_HOME`, so
> inside the sandbox OpenCode always resolves to the default `~/.config/opencode`
> and `~/.local/share/opencode` paths — matching the mount destinations.

### Authentication

OpenCode stores provider credentials in `~/.local/share/opencode/auth.json`,
which is copied into the clone **best-effort**. A missing `auth.json` is not an
error: OpenCode also supports API-key auth via provider environment variables
(e.g. `ANTHROPIC_API_KEY`), which you can pass through with `env.inherit`.

### What the clones contain

`~/.config/opencode`:

| Path | Source | Why |
|------|--------|-----|
| `config.json`, `opencode.json` | copied from `~/.config/opencode` | Optional — user configuration |
| `themes/` | copied from `~/.config/opencode` | Optional — custom themes |
| (everything else) | empty | Fresh state for this run |

`~/.local/share/opencode`:

| Path | Source | Why |
|------|--------|-----|
| `auth.json` | copied from `~/.local/share/opencode` | Best-effort — provider credentials |
| `storage/`, `log/`, `project/`, `snapshot/` | created empty | Fresh state for this run |

### Lifecycle

```
inner run -p opencode
  └─ applyOpencode()
       ├─ prepareOpencodeConfig()
       │    ├─ create /tmp/inner-opencode-config-XXXXXX/
       │    └─ copy config.json, opencode.json, themes/  (if present)
       └─ prepareOpencodeData()
            ├─ create /tmp/inner-opencode-data-XXXXXX/
            ├─ copy auth.json  (if present)
            └─ mkdir storage/ log/ project/ snapshot/  (empty)
  └─ mount /tmp/inner-opencode-config-XXXXXX -> ~/.config/opencode     inside sandbox
  └─ mount /tmp/inner-opencode-data-XXXXXX   -> ~/.local/share/opencode inside sandbox
  └─ [agent runs, writes sessions/logs/storage to the clone]
  └─ sandbox exits -> rm -rf both temp dirs
     ~/.config/opencode and ~/.local/share/opencode on the host are untouched
```

### Consequences

- The agent **can authenticate** (via `auth.json` or a provider API-key env var).
- The agent **cannot read** previous sessions, logs, or project state from the host.
- Any session data the agent writes **disappears** when the sandbox exits.
- The host OpenCode directories stay **pristine** regardless of what the agent does.

---

## Default Profile

`inner run` (without `-p`) uses the profile configured in `~/.config/inner/config.toml`:

```toml
# ~/.config/inner/config.toml
default_profile = "shell"
```

New installations set `default_profile = "shell"` automatically. To change it:

```bash
inner config edit   # opens config.toml in $EDITOR
```

Or edit directly:

```toml
default_profile = "claude-interactive"
```

The precedence is: **`-p` flag > `default_profile` in the project config (`.config/inner.toml` and the other [project files](commands.md#inner-config)) > `default_profile` in `~/.config/inner/config.toml` > `"default"`** (hard fallback). `inner verify` and `inner profile show` without a profile follow the same chain.

`default_profile` can also be a path to a profile file. In a project config a relative path is resolved against the project's directory, so subdirectories that inherit the config find the same file.

---

## Managing Profiles

```bash
# List all profiles
inner profile list

# List with scope, path, and shadowed profiles
inner profile list --wide

# Show profile content (no argument: the current default profile)
inner profile show shell

# Create a new profile (opens $EDITOR)
inner profile new my-profile

# Edit an existing profile
inner profile edit my-profile

# Clone a profile as a starting point
inner profile clone claude-interactive my-agent

# Validate all profiles
inner profile validate --all

# Download and install a profile from a URL
inner profile install https://example.com/my-profile.toml

# Install with a custom local name
inner profile install https://example.com/my-profile.toml --name my-custom-name

# Overwrite an existing profile
inner profile install https://example.com/my-profile.toml --force
```

### `inner profile install` {#inner-profile-install}

Downloads a profile TOML from an HTTP/HTTPS URL and installs it in `~/.config/inner/profiles/`.

```
inner profile install URL [--name NAME] [--force] [--sha256 DIGEST]
```

| Flag | Description |
|------|-------------|
| `--name NAME` | Override the profile name (default: derived from the last URL path segment, `.toml` stripped) |
| `--force` | Overwrite an existing profile with the same name |
| `--sha256 DIGEST` | Refuse to install if the downloaded content has a different sha256 |

The TOML is validated before writing to disk, and the install prints the sha256 of the
downloaded bytes plus every validation warning the profile produces.

Installing is an explicit act of trust: an installed profile is a **local** profile, so
`inner run -p <name>` runs it without the consent gate and without the hardening that
`inner run -p <url>` applies. Read what the install printed — and `inner profile show
<name>` — before running it.

---

## Example: Minimal Custom Profile

```toml
schema_version = "1"
name           = "python-sandbox"
description    = "Isolated Python environment, no network"

[sandbox]
network = false

[mounts]
"~/projects/myapp" = { dest = "~/projects/myapp", mode = "rw" }

[env]
inherit  = ["TERM", "LANG", "HOME", "PATH"]
set      = { "PYTHONDONTWRITEBYTECODE" = "1" }

[git]
strip_sections = ["credential"]
overrides      = { "push.default" = "nothing" }

[entrypoint]
cmd         = "bash"
interactive = true
workdir     = "~/projects/myapp"

[noop]
block = ["pip", "pip3"]
```
