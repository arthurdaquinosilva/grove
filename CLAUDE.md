# grove

A terminal UI for git, sibling of pulse (../pulse) and harbor (../harbor), built on tuikit (../tuikit). It must look
and behave like them: follow tuikit's DESIGN.md, and put shared UI changes in tuikit, not here.

## Goal

What grove should do, as agreed when it was planned (2026-12-11). Like pulse, it explains what it shows.

- **Graph:** the commit graph drawn in the card style, with a side panel showing what the selected commit really
  is: its tree, its parents, its blob ids.
- **"What will this do?":** before a rebase, reset, cherry-pick or force-push, show the graph before and after, and
  which commits become unreachable (kept only by the reflog).
- **Changes:** work tree, index and HEAD side by side; staging by file and by hunk.
- **Branches:** local, remote and tags, ahead/behind counts.
- **Reflog:** every place HEAD has been, so "I lost my commits" is recoverable.
- **Learn:** objects, refs, the index, packfiles, how merge-base works, why `git status` is slow on huge repos.
- **Data:** run the `git` command for anything that must be exactly right (it is the reference implementation, and
  honours the user's config and hooks); read `.git` directly only where that is much faster and simple to get right.

## Lessons from harbor and pulse

- Text from a repository (paths, commit messages, author names, branch names in some cases) is hostile: run it
  through `repo.Clean` before it is drawn, and fuzz anything that parses git output.
- Prefer machine formats from git (`-z`, `--porcelain=v2`, `--format` with NUL separators) to parsing human output.
- Keep a source/model split like pulse's Source and Sampler: reading git is separate from deciding what to show, and
  a made-up `Demo` repository drives tests, screenshots and `--demo`.
- Cards cut lines that are too long, so `frametest` cannot see text laid out wider than its card: compare
  `make frames` before and after a layout change, and test text widths directly.
- Test against real repositories, not only fixtures: huge histories, merges, submodules, worktrees, detached HEAD,
  an empty repository, non-UTF-8 paths.
- harbor grew `doctor`, `record`, a man page, CI, and release targets; copy those patterns when grove needs them.

## Layout

- `internal/git`: runs git (`Runner`: no index lock, no lazy fetch, no colour) and parses its machine formats. Every
  parser is fuzzed (`make fuzz`) and must never panic.
- `internal/repo`: `Source`, what grove reads, with `Git` (the git command) and `Demo` (the made-up "lantern"
  repository behind tests, screenshots and `--demo`; keep it realistic: tests and docs/*.svg depend on it).
  `Clean` makes repository text safe to draw.
- `internal/graph`: lays out lanes, a row per commit, with lines above or below it where lanes join or split, so a
  dot only ever meets vertical lines (a font puts ● where it likes; box-drawing lines sit mid-cell); pure, fuzzed.
- `internal/plan`: "What will this do?": the before and after graphs and the commits a rebase, reset,
  cherry-pick, force-push, merge or pull would create or leave unreachable. It asks the Source and changes nothing.
- `internal/ops`: the commands behind history edits (squash, fixup, drop, edit, reword, move, amend into, reset
  author, autosquash): an interactive rebase with a to-do list grove writes, full ids, one line per commit. It
  refuses ranges with merges. Tested against real git.
- `Source.Exec` runs every command that changes the repository: no terminal, no editor (grove supplies the to-do
  list and message), the user's config and hooks. The Demo answers `ErrDemo` except for staging and branches.
- `internal/ui`: views (`view_*.go`) and what their keys do (`act_*.go`, `staging.go`, with lazygit's keys,
  as the user chose). `interact.go` holds menus, prompts, questions, the commit box and the command log; all
  follow DESIGN.md: no modals. `theme.go` says what each colour means; keep it true.

## Working here

- `make check` before committing; `make frames` to look at every view as text; `make screenshots` after visual
  changes, and look at them.
- `make live-frames REPO=path` renders every screen from a real repository. Tried so far: grove's siblings, a
  776-commit history, git.git as a blobless partial clone (86k commits, 1000 refs: loads in under a second), an
  empty repository, detached HEAD, a mid-merge conflict, a submodule, a worktree, and non-UTF-8 and escape-laden
  paths and messages.
- Anything that rewrites history or can lose commits is previewed (a plan with `run` set, run by enter) or asked
  about first; everything grove runs goes to the command log. `ops_test.go` in `internal/ui` drives real
  repositories through the keys: add a test there for each new action.
- Previews must say what git will do: `TestPreviewsMatchGit` runs the real command in random repositories and
  compares (`make verify` for 100 of them). Change `internal/plan` only with it passing.
- git 2.23 is the minimum (`git.MinVersion`); newer features need a fallback, and `make test-git-versions` runs the
  tests against git 2.39 and 2.24 in containers (it caught `rev-list --stdin` refusing `--not --all` before 2.42).
  Tests must not use features newer than the minimum either (`git init -b` is 2.28).
- Every view must fill every size in every theme (`frametest`), and mono must stay readable.
- grove and tuikit are public. A release: date CHANGELOG.md, tag, `make dist` from the tag, a GitHub release with
  dist/*, then `make formula` and push the result to github.com/arthurdaquinosilva/homebrew-tap as Formula/grove.rb.
- `make lint` (staticcheck, govulncheck, mandoc) before a release; flags go in `docs/grove.1` (a test checks it);
  user-visible changes go in CHANGELOG.md.
- `grove --debug FILE` logs every git command with its time: the first place to look when something is slow.
