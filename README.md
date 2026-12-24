# grove

A terminal UI for git that explains what it shows: the commit graph and the objects behind it, the index, branches,
the reflog and the stash. It does the everyday work of lazygit, with lazygit's keys, and previews what a rebase,
reset, cherry-pick or force-push would do before it runs.

![The graph, and a commit as git stores it](docs/graph.svg)

grove shares its look with [pulse](https://github.com/arthurdaquinosilva/pulse) and
[harbor](https://github.com/arthurdaquinosilva/harbor) through [tuikit](https://github.com/arthurdaquinosilva/tuikit).

```sh
make run              # build and start in this directory
./bin/grove ~/code/x  # or point it at another repository
./bin/grove --demo    # a made-up repository, to look around
make check            # gofmt, vet, tests
make install          # the binary and man page, under /usr/local (PREFIX=…)
```

### Installing

With Homebrew, on macOS or Linux:

```sh
brew tap arthurdaquinosilva/tap
brew trust arthurdaquinosilva/tap      # Homebrew 7 asks before loading a third-party tap
brew install grove                     # brew upgrade grove for new releases
```

Or download a binary from the [releases](https://github.com/arthurdaquinosilva/grove/releases) (static, for macOS
and Linux on Intel and ARM; `SHA256SUMS` lists their checksums).

From source: Go 1.21 or newer (`brew install go`), which downloads the exact toolchain grove asks for by itself.
Build as yourself, then install with sudo, which only copies files:

```sh
make && sudo make install          # /usr/local/bin/grove and its man page
make install PREFIX=~/.local       # or without sudo, if ~/.local/bin is on your PATH
```

`grove doctor` checks your git and the repository and explains what it finds: which newer git features grove can
use, whether the clone is shallow or partial, how objects are packed, and how long `git status` takes there, with
what would make it faster. `grove --debug FILE` logs every git command grove runs, with its time.

## Views

grove uses lazygit's keys (`?` lists them all) and explains each thing it shows.

- **Graph** (1): every branch's history in lanes, newest first, with the lines where they join and split (or the
  dots alone, with `graph = "dots"`). The selected commit's history (what it builds on, and what was built on it)
  stays bright while the rest dims, so its branch stands out. The side panel shows the selected commit exactly
  as git stores it (its tree, parents, author and committer lines), the top of its tree with blob ids and sizes,
  and the files it changed. `enter` lists a commit's files and `enter` on a file shows its diff, as in lazygit
  (also in the Reflog and Stash); `esc` steps back. On a commit: reword (`r`), squash (`s`), fixup (`f`), drop (`d`), edit (`e`), move
  (`ctrl+j`/`ctrl+k`), amend the staged changes into it (`A`), revert (`t`), copy and paste for cherry-pick (`C`,
  `V`), reset to it (`g`), branch or tag it (`n`, `T`), bisect (`b`), change its author or add a co-author (`a`).
  `ctrl+s` filters the graph by path, author, or a text some commit added or removed (`git log -S`); `W` marks a
  commit to compare others with. In a commit's files,
  `space` picks files, lines or hunks for a custom patch, and `ctrl+p` takes it out of the commit, moves it into
  a commit of its own or to the index, or applies it to the work tree; `` ` `` shows them as a tree. `i` plans
  an interactive rebase down to a commit: set each step (pick, squash, fixup, drop, edit, reword), reorder them,
  and run them all at once. `B` marks a commit as a rebase's base, so that rebasing onto a branch (`r` in
  Branches) takes only the commits above it (`git rebase --onto`).
- **Changes** (2): every path whose HEAD, index and work tree versions differ, with all three blob ids side by
  side and the staged and unstaged diffs, drawn as git-split-diffs draws them: old and new side by side with line
  numbers, syntax highlighting, and the words that changed picked out (one column when the terminal is narrow). `space` stages or unstages a file, `a` everything; in the detail
  (`enter`) `space` stages single lines (`v` for a range) or hunks (`a` switches), and a conflicted file's
  conflicts are resolved one by one (`o` ours, `t` theirs, `b` both), each shown with its base, what both sides
  started from, between ours and theirs (worked out with `git merge-file --diff3` when the file lacks it). `c` commits, `A` amends, `x` and `D`
  discard, `s` stashes, `i` ignores. `` ` `` shows the files as a tree, `ctrl+b` only staged, unstaged,
  tracked or untracked ones, and `ctrl+f` finds the commit your changes build on, to fix it up.
- **Branches** (3): local branches, remote-tracking branches, tags and remotes (`[` `]` switch), how far each is
  ahead of and behind HEAD, and its upstream. Check out, create, rename, delete (locally or on the remote), merge,
  rebase onto, fast-forward, set the upstream, push tags, add and edit remotes. Worktrees and submodules too:
  add, update and remove them, or open one in grove (`space`; `esc` comes back from a submodule).
- **Reflog** (4): every place HEAD has been. Commits no branch or tag reaches any more are marked ×: only the
  reflog keeps them, and `b` puts a branch on one to keep it for good.
- **Stash** (5): apply, pop, drop, rename, or turn a stash into a branch.
- **Learn** (6): objects, refs, the index, packfiles, merge-base, the reflog, the stash, how history is rewritten,
  `--onto`, worktrees, submodules, custom patches, and why `git status` is slow on huge repositories.

Everywhere: push (`P`), pull (`p`), fetch (`f`), undo and redo through the reflog (`z`, `Z`), continue or abort a
rebase or merge (`m`), the command log (`@`), a shell command (`:`), your own commands (`!`), search (`/`, then
`n` `N`), diffs without whitespace changes or with more context (`ctrl+w`, `{` `}`), and a recent repository
(`ctrl+r`). `?` shows the current view's keys; `a` there shows them all.

## Configuration

Everything is optional. `grove --init-config` writes a commented `~/.config/grove/config.toml` to start from:

```toml
theme = "dark"              # dark, light, colorblind, mono
tab = "graph"               # the view grove opens on
graph = "lines"             # or "dots": each commit a dot in its lane, and no lines
graph_dot = "●"             # the character a commit is drawn as, or its code: "U+25CF"
ignore_whitespace = false   # diffs: ctrl+w
context = 3                 # diffs: { }
tree = false                # changed files as a tree: `
refresh = "2s"              # how often to look for changes made outside grove, or "off"

# Your own commands, in the menu ! opens, each on its key. {commit} {short} {branch} {file} {root}
# are replaced by the selection, shell-quoted; they run in your terminal.
command.t = "make test"
command.l = "git log --stat -1 {commit}"
```

## What will this do?

Before anything that rewrites history or throws commits away (a rebase onto a branch, `reset --hard`, a
cherry-pick, a force push, an undo that moves a branch back), and before a merge or a pull of a branch that has
diverged, grove draws the graph before and after, lists the commits that would be created and those no branch would
reach any more, and warns about what could go wrong, such as uncommitted changes that `reset --hard` would destroy,
or the files a merge would conflict on (worked out in advance with `git merge-tree`, from git 2.38). `enter` runs it; `esc` goes back. Smaller rewrites
(squash, drop, reword) ask first, and everything grove ran is in the command log (`@`), with what git said.

![What would git rebase do?](docs/rebase.svg)

![A commit's history bright, the rest dimmed](docs/related.svg)

**Blame** (`b` on a file, in Changes or a commit's files): each line with the commit that last changed it. `enter`
shows that commit in the graph, `L` every commit that changed the line (`git log -L`), and `[` the file as it was
before that commit, to see past one that only moved or reformatted the line.

![Blame: the commit behind each line](docs/blame.svg)

## How it runs git

grove runs the `git` command for everything, in machine formats (`-z`, `--porcelain=v2`, NUL-separated
`--format`), so it sees exactly what git sees, with your configuration. It reads with `GIT_OPTIONAL_LOCKS=0`, so
its background refresh never takes the index lock from your own commands, and `GIT_NO_LAZY_FETCH=1`, so looking at
a partial clone never goes to the network. Commands that change the repository run only when you press a key for them. They run with your configuration and
hooks, without a terminal (`GIT_TERMINAL_PROMPT=0`, so a password prompt fails instead of hanging; `t` then reruns
the command in the terminal), and with grove writing the rebase to-do list and the commit message where git would
open an editor. Interactive rebases use full commit ids and refuse ranges with merges, so a rewrite never
flattens a merge by accident. (Cherry-pick previews ask `git merge-tree`, which writes objects no ref keeps; git's
usual garbage collection removes them.)

Previews are checked against git itself: a test makes random repositories, runs the real rebase, reset,
cherry-pick or push, and compares what git created and orphaned with what grove said. Cherry-pick previews use
`git merge-tree` to say in advance whether the pick would conflict, and in which files, or would be empty.

grove needs git 2.23 or newer, and uses newer features when it finds them (ahead/behind counts in one command from
2.41, conflict prediction from 2.40, no lazy fetching from 2.44).

It reloads by itself when HEAD, a ref, the reflog or the index changes. The graph reads history 3000 commits at a
time, the next part as you scroll near the end: well under a second each, even in git's own history.
