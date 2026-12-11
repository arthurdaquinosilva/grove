# grove

A terminal UI for git that explains what it shows: the commit graph and the objects behind it, the index, branches,
the reflog, and a preview of what a rebase, reset, cherry-pick or force-push would do before it runs.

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

`grove doctor` checks your git and the repository and explains what it finds: which newer git features grove can
use, whether the clone is shallow or partial, how objects are packed, and how long `git status` takes there, with
what would make it faster. `grove --debug FILE` logs every git command grove runs, with its time.

## Views

- **Graph** (1): every branch's history in lanes, newest first. The side panel shows the selected commit exactly
  as git stores it (its tree, parents, author and committer lines), the top of its tree with blob ids and sizes,
  and the files it changed, each as the blob it was before and after.
- **Changes** (2): every path whose HEAD, index and work tree versions differ, with all three blob ids side by
  side and the staged and unstaged diffs. `s` stages and `u` unstages a file; in the detail (`enter`) they stage
  and unstage single hunks.
- **Branches** (3): local branches, remote-tracking branches and tags, how far each is ahead of and behind HEAD,
  and its upstream.
- **Reflog** (4): every place HEAD has been. Commits no branch or tag reaches any more are marked ×: only the
  reflog keeps them, and `b` puts a branch on one to keep it for good.
- **Learn** (5): objects, refs, the index, packfiles, merge-base, the reflog, and why `git status` is slow on huge
  repositories.

## What will this do?

Select a branch or commit and press `r` (rebase onto it), `x` (reset --hard to it), `c` (cherry-pick it) or `P`
(force-push the current branch). grove draws the graph before and after, lists the commits that would be created
and those no branch would reach any more, and warns about what could go wrong, such as uncommitted changes that
`reset --hard` would destroy. Nothing runs: grove shows the command to type.

![What would git rebase do?](docs/rebase.svg)

## How it reads git

grove runs the `git` command for everything, in machine formats (`-z`, `--porcelain=v2`, NUL-separated
`--format`), so it sees exactly what git sees, with your configuration. It reads with `GIT_OPTIONAL_LOCKS=0`, so
its background refresh never takes the index lock from your own commands, and `GIT_NO_LAZY_FETCH=1`, so looking at
a partial clone never goes to the network. The only commands that change anything are `git add`,
`git restore --staged`, `git apply --cached` (staging) and `git branch` (rescuing a lost commit), and only when you
press `s`, `u` or `b`. (Cherry-pick previews ask `git merge-tree`, which writes objects no ref keeps; git's usual
garbage collection removes them.)

Previews are checked against git itself: a test makes random repositories, runs the real rebase, reset,
cherry-pick or push, and compares what git created and orphaned with what grove said. Cherry-pick previews use
`git merge-tree` to say in advance whether the pick would conflict, and in which files, or would be empty.

grove needs git 2.23 or newer, and uses newer features when it finds them (ahead/behind counts in one command from
2.41, conflict prediction from 2.40, no lazy fetching from 2.44).

It reloads by itself when HEAD, a ref, the reflog or the index changes, and reads the newest 3000 commits, which
takes well under a second even in git's own history.

tuikit is a private module for now: you need read access to it (the Makefile sets `GOPRIVATE`).
