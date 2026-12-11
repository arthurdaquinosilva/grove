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
- harbor grew `doctor`, `record`, a man page, CI with a read-only tuikit deploy key, and release targets; copy those
  patterns when grove needs them.

## Working here

- `make check` before committing; `make frames` to look at every view as text.
- Every view must fill every size in every theme (`frametest`), and mono must stay readable.
- tuikit is private: the Makefile sets GOPRIVATE.
