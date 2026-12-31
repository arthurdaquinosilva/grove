# Changelog

All notable changes to grove. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.9.0] - 2026-12-31

### Changed
- Lists beside a detail take only the width their rows need, from 30% up to the 56% they always had: in Changes and
  in a commit's or stash's files, the diff gets the rest. The graph, branches, reflog and stash lists keep their
  share, as their messages want it.
- A diff hunk that only adds lines (a new or untracked file) or only removes them takes one column across the whole
  card, instead of a side-by-side view with one half empty.
- Text meant to be read whole is no longer cut with `…`: menu descriptions wrap (tuikit v0.9.0), help shows long keys
  in full, and the notes beside a file's three versions ("untracked: git does not know it yet") move to their own
  line when they do not fit.

## [0.8.0] - 2026-12-23

### Added
- `graph_dot` in the settings chooses the character a commit is drawn as in the graph, for a font whose `●` sits off
  the graph's lines: the character itself, or its code, such as `"U+25CF"`.

## [0.7.0] - 2026-12-16

### Added
- `--cards filled` (or `cards = "filled"` in the settings) draws each card on a background barely off the terminal's,
  instead of a border, as in the sibling tools. Bordered stays the default.

## [0.6.2] - 2026-12-14

### Changed
- The graph with lines dims the commits unrelated to the selected one too, as the dots-only graph does.
- The graph's lines are all one quiet colour; only the dots keep their lane's colour.

## [0.6.1] - 2026-12-14

### Changed
- The graph draws its lines again by default, where lanes join and split. `graph = "dots"` in the config file keeps
  the dots alone, with the selected commit's history bright and the rest dimmed.

## [0.6.0] - 2026-12-14

### Added
- A conflict shows its base, what both sides started from, beside ours and theirs (in columns when there is room),
  even with git's default `merge.conflictStyle`, which leaves it out of the file: grove works it out from the index
  (`git merge-file --diff3`).
- Merges are previewed (`M` in Branches): a fast-forward, or the merge commit, with the files it would conflict on
  (`git merge-tree`, git 2.38 and newer). So is a pull when the branch and its upstream have diverged, as a merge or,
  under `pull.rebase`, a rebase.
- The graph reads all of the history, 3000 commits at a time as you scroll near the end, not only the newest 3000.
- Blame (`b` on a file in Changes or in a commit's files): each line with the commit that last changed it; `enter`
  shows the commit in the graph, `L` the line's history (`git log -L`), `[` the file before that commit.
- The graph filter (`ctrl+s`) finds the commits that added or removed a text (`git log -S`).
- The graph keeps the selected commit's history bright, what it builds on and what was built on it, and dims the
  rest, which shows the branches the dots alone leave out.

### Fixed
- `p` on a branch that has diverged from its upstream failed with git 2.33 and newer, which refuse to pull without
  being told to merge or rebase: grove now passes `--no-rebase` or `--rebase`, as `pull.rebase` says.

## [0.5.1] - 2026-12-14

### Added
- Homebrew: `brew tap arthurdaquinosilva/tap`, `brew trust arthurdaquinosilva/tap`, `brew install grove`, on macOS
  and Linux. Building from source needs no access setup now that grove and tuikit are public.

### Fixed
- With git older than 2.26, the preview of a rebase above a marked base (`B`) said commits already in place would
  be kept; those gits copy them. The preview now asks which git it runs against.

## [0.5.0] - 2026-12-12

### Changed
- The graph draws each commit as a dot in its branch's lane, without the lines between them: terminals draw
  lines edge to edge but a dot from the font, smaller, so a line through a dot showed a gap on each side.
  `graph = "lines"` in the config file brings the lines back.

## [0.4.0] - 2026-12-12

### Added
- Interactive rebase mode (`i` in the Graph): plan a step for each commit down to the selected one (pick, squash,
  fixup, drop, edit, reword) and their order, see the to-do list git will get, and run it all as one rebase.
- Rebase base (`B`): mark a commit, and rebasing onto a branch (`r` in Branches) replays only the commits above
  it (`git rebase --onto`). The preview handles it, checked against git like the others.
- A config file, `~/.config/grove/config.toml` (`--config`, `--init-config`): theme, the view to open on, diff
  options, the files tree, the refresh interval, and your own commands in a `!` menu, with the selected commit,
  branch or file filled in.
- A commit's files as a tree (`` ` ``), as in Changes.
- Help scrolls, and `a` in it lists every view's keys, not only the current one's.
- Learn: worktrees, submodules, custom patches, and `--onto` with many edits at once.

## [0.3.0] - 2026-12-12

### Changed
- The graph draws lanes joining and splitting on lines of their own, above or below the commit (`├─╯`, `├─╮`),
  so a commit's dot only ever meets vertical lines: many fonts set ● below the middle of the line, so a line
  meeting it from the side missed its middle. The selection skips these lines, and the Graph's "1–10 of 55"
  counts commits.

## [0.2.0] - 2026-12-12

### Added
- Search: `/` searches the list or detail where the keys are; `n` and `N` go to the next and previous match.
- Graph: `ctrl+s` filters by path or author (git log's own filter, parents rewritten); `W` marks a commit to
  compare with, and `enter` on another lists what differs between them.
- Custom patches: in a commit's files, `space` picks a file, and in its diff a line (`a`: its hunk); `ctrl+p`
  takes the patch out of the commit, moves it into a new commit after it or out to the index, applies it to the
  work tree forward or in reverse, or copies it.
- Branches: Worktrees and Submodules sub-tabs. Add, remove and prune worktrees (`w` on a branch adds one for it);
  update, add, re-point and remove submodules; open either in grove (`esc` comes back from a submodule).
  Branches and tags sort by name or date (`s`).
- Changes: a tree view (`` ` ``), where `space` on a directory stages all of it; `ctrl+b` shows only staged,
  unstaged, tracked or untracked files; `ctrl+f` finds the commit the changes build on, for `F` or `A`.
- Commits: `a` resets or sets the author, or adds a Co-authored-by trailer.
- Diffs: `ctrl+w` ignores whitespace, `{` `}` change the lines of context; the diff's card says when either is on.
- `ctrl+r` switches to a repository grove opened before, also when started outside one.

### Fixed
- In a linked worktree, grove now notices ref changes made elsewhere: refs live in the main `.git`.

## [0.1.0] - 2026-12-12

The first version.

### Added
- Graph: every branch's history in lanes, with the selected commit as git stores it (tree, parents, author and
  committer), the top of its tree with blob ids, and the files it changed.
- Changes: HEAD, index and work tree blob ids side by side, staged and unstaged diffs, staging and unstaging by file
  and by hunk.
- Branches: local and remote branches, tags and remotes, ahead and behind HEAD, upstreams.
- Reflog: every place HEAD has been, commits only the reflog keeps marked, and a branch to rescue one.
- What will this do? runs what it previews: enter runs the rebase, hard reset, cherry-pick or force push shown.
- What will this do?: rebase, reset --hard, cherry-pick and force-push previews with the graph before and after,
  the commits created and left unreachable, and warnings. Cherry-pick previews say in advance whether a pick would
  conflict, and in which files, or be empty (git 2.40 and newer).
- Stash: every entry with the files it holds; apply, pop, drop, rename, and a branch from a stash.
- lazygit's actions, with lazygit's keys (`?` lists them): commit (with or without hooks, or in your editor),
  amend, reword, squash, fixup, drop, edit, move, amend into an older commit, `fixup!` commits and autosquash,
  reset author, revert, cherry-pick by copy and paste, soft, mixed and hard resets, bisect, branch and tag
  creation, deletion (locally and on the remote), renaming, merging, rebasing, fast-forwarding, upstreams, remotes,
  push, pull and fetch, stashing, discarding, ignoring, continue, abort and skip, undo and redo through the reflog,
  a command log (`@`) and shell commands (`:`).
- Staging by line, and resolving conflicts one by one (ours, theirs or both).
- As in lazygit, enter on a commit (or a reflog entry or a stash) lists the files it changed, and enter on a
  file shows its diff; c checks a file out as it was in that commit.
- Diffs look like git-split-diffs: the old and new versions side by side (one column when narrow) with line
  numbers, syntax highlighting in the theme's colours, tinted removed and added lines, and the words that changed
  within a line picked out. An open diff takes the whole width.
- Clicks work as in lazygit: a row selects it, the selected row again opens its detail, and a click in a diff
  selects that line (or conflict) to stage.
- Learn: objects, refs, the index, packfiles, merge-base, the reflog, the stash, how history is rewritten, and why
  `git status` is slow.
- `grove doctor`, `--debug`, `--demo`, themes (dark, light, colorblind, mono), a man page, `make install`,
  `make dist`.
- git 2.23 and newer, tested against 2.39 and 2.24; older gits are refused with a message saying why.

### Security
- Text from repositories (paths, messages, names, diffs) is stripped of terminal escape sequences, C1 controls,
  invalid UTF-8, bidirectional overrides and zero-width characters before it is drawn, and quoted in the debug log.
- grove reads without the index lock and, from git 2.44, without fetching missing objects in partial clones.
- A file's diff is read up to 1 MiB, so a huge generated file cannot make grove read it whole.
- Commands that change the repository run without a terminal, so a credential prompt cannot hang grove; grove's
  rebase to-do lists name commits by full id and keep each subject to one line, so a commit message cannot add
  steps to a rebase.

[Unreleased]: https://github.com/arthurdaquinosilva/grove/compare/v0.9.0...HEAD
[0.9.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.6.2...v0.7.0
[0.6.2]: https://github.com/arthurdaquinosilva/grove/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/arthurdaquinosilva/grove/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/arthurdaquinosilva/grove/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/arthurdaquinosilva/grove/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/arthurdaquinosilva/grove/releases/tag/v0.1.0
