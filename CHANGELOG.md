# Changelog

All notable changes to grove. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

The first version.

### Added
- Graph: every branch's history in lanes, with the selected commit as git stores it (tree, parents, author and
  committer), the top of its tree with blob ids, and the files it changed.
- Changes: HEAD, index and work tree blob ids side by side, staged and unstaged diffs, staging and unstaging by file
  and by hunk.
- Branches: local and remote branches and tags, ahead and behind HEAD, upstreams.
- Reflog: every place HEAD has been, commits only the reflog keeps marked, and a branch to rescue one.
- What will this do?: rebase, reset --hard, cherry-pick and force-push previews with the graph before and after,
  the commits created and left unreachable, and warnings. Cherry-pick previews say in advance whether a pick would
  conflict, and in which files, or be empty (git 2.40 and newer).
- Learn: objects, refs, the index, packfiles, merge-base, the reflog, and why `git status` is slow.
- `grove doctor`, `--debug`, `--demo`, themes (dark, light, colorblind, mono), a man page, `make install`,
  `make dist`.
- git 2.23 and newer, tested against 2.39 and 2.24; older gits are refused with a message saying why.

### Security
- Text from repositories (paths, messages, names, diffs) is stripped of terminal escape sequences, C1 controls,
  invalid UTF-8, bidirectional overrides and zero-width characters before it is drawn, and quoted in the debug log.
- grove reads without the index lock and, from git 2.44, without fetching missing objects in partial clones.
- A file's diff is read up to 1 MiB, so a huge generated file cannot make grove read it whole.
