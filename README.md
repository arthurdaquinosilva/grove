# grove

A terminal UI for git that explains what it shows: the commit graph and the objects behind it, the index, branches,
the reflog, and a preview of what a rebase, reset or force-push would do before it runs.

Early work: the frame, tabs, help and Learn view are in place, and the header shows the repository and where HEAD
is; the git views come next. grove shares its look with [pulse](https://github.com/arthurdaquinosilva/pulse) and
[harbor](https://github.com/arthurdaquinosilva/harbor) through [tuikit](https://github.com/arthurdaquinosilva/tuikit).

```sh
make run              # build and start in this directory
./bin/grove ~/code/x  # or point it at another repository
make check            # gofmt, vet, tests
```

tuikit is a private module for now: you need read access to it (the Makefile sets `GOPRIVATE`).
