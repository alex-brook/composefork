# importer

A dummy program that imports composefork's Go API, as its own module so that it
goes through what a real consumer does. It prints results as JSON on stdout and
progress on stderr.

```
go generate
go build
./importer -dir /path/to/worktree up
```
