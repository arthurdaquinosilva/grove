# Security policy

## Supported versions

Only the latest release gets security fixes.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private vulnerability reporting instead: on the repository, open
**Security → Report a vulnerability**. You should hear back within a week. Include steps to reproduce and the impact
you expect.

## What is in scope

grove reads repositories made by other people, and changes yours only when you ask:

- **Changes.** grove runs `git add`, `git restore --staged`, `git apply --cached` and `git branch` only on a key you
  press, and asks before creating a branch. Anything that changes the work tree, the index, a ref or a remote without
  that is in scope. Previews (`r`, `x`, `c`, `P`) must never run the command they preview.
- **Text from repositories is hostile.** Paths, commit messages, author names, branch and tag names and diff
  contents are chosen by whoever made the repository. Bugs where such text moves the cursor, changes colours, sets
  the terminal's title, reorders text, crashes grove, makes it allocate without bound, or is passed to git as an
  option rather than a name are in scope.
- **The `--debug` log** holds the arguments of every git command, which include paths and branch names. It is
  created readable only by you and quotes control characters; a way to make it do otherwise is in scope.
- **The network.** grove never fetches or pushes. A way to make it contact a remote (a partial clone fetching
  missing objects on git 2.44 or newer, for example) is in scope.

Out of scope: what git itself does with your configuration and hooks, which grove honours as the git command
would.
