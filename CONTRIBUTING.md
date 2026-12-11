# Contributing to grove

Thanks for helping. grove aims to be correct, clear and to explain what it shows, so changes are judged on those.

## Getting started

```sh
make run              # build and start in this repository
make check            # gofmt + vet + tests: run before every commit
```

Go 1.26 or newer (go.mod asks for the 1.27.5 toolchain, which go fetches), and git 2.23 or newer. The UI kit,
[tuikit](https://github.com/arthurdaquinosilva/tuikit), is a private module for now: you need read access, and Go
must fetch it directly rather than through the public proxy. The Makefile sets this up; for plain `go` commands, run
`go env -w GOPRIVATE=github.com/arthurdaquinosilva/*` once. To change grove and tuikit together, check tuikit out
next to grove and run `go work init . ../tuikit` (go.work is not committed).

## How the code is laid out

- `internal/git`: runs git (`Runner`) and parses its machine formats. Every parser is fuzzed and must never panic.
- `internal/repo`: `Source`, what grove reads, with `Git` (the git command) and `Demo`, the made-up "lantern"
  repository behind tests, screenshots and `--demo`. `Clean` makes repository text safe to draw.
- `internal/graph`: lays out the commit graph's lanes. Pure and fuzzed.
- `internal/plan`: "What will this do?": what a rebase, reset, cherry-pick or force-push would create and leave
  unreachable. It asks the Source and changes nothing.
- `internal/ui`: the views, built from tuikit. `theme.go` says what each colour means.
- `cmd/grove`: flags, `grove doctor` and the `--debug` log.

## Making a change

- **git is the reference.** Read with the git command, in a machine format (`-z`, `--porcelain=v2`, `--format` with
  NUL separators), and fuzz any new parser (`make fuzz`).
- **Previews must say what git will do.** `TestPreviewsMatchGit` runs the real command in random repositories and
  compares; run `make verify` after any change to `internal/plan`.
- **Older gits.** git 2.23 is the minimum. A newer feature needs a fallback, and `make test-git-versions` (Docker)
  runs the tests against git 2.39 and 2.24. Tests must not use newer features either (`git init -b` is 2.28).
- **Real repositories.** Fixtures are not enough: try `make live-frames REPO=path` on a large history, a mid-merge
  conflict, a submodule, a worktree, detached HEAD, an empty repository and a partial clone.
- **Text from the repository** goes through `repo.Clean` before it is drawn.
- **UI.** Follow tuikit's DESIGN.md. Every view must fill every terminal size in every theme (`frametest`); mono must
  stay readable. Look at the result with `make frames` and `make screenshots`. A change to a shared component
  belongs in tuikit.
- **Demo.** Keep `repo.Demo` realistic: tests and the screenshots depend on it.
- **Flags** go in `docs/grove.1`; a test checks it.

## Before you open a pull request

`make check` and `make lint` pass, `make verify` passes if `internal/plan` changed, the changelog says what changed
for users, and the screenshots are regenerated if a view changed.
