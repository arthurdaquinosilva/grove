package ui

import "github.com/arthurdaquinosilva/tuikit/learn"

// topics explain what grove shows. Each names its exact source, so a
// curious reader can go and look.
var topics = []learn.Topic{
	{
		Title:  "Git is a key-value store of four kinds of object",
		Source: ".git/objects · git cat-file -p <id>",
		Body: []string{
			"Everything git keeps is an object named by the hash of its contents: a blob is a file's bytes, a tree is a directory listing (names pointing at blobs and other trees), a commit points at one tree plus its parent commits, author and message, and a tag names a commit. Change one byte of a file and its blob gets a new name, so every tree above it and the commit do too. That is why a commit id pins down the entire project, history included.",
		},
	},
	{
		Title:  "Branches are just files holding a commit id",
		Source: ".git/HEAD · .git/refs/heads/ · .git/packed-refs",
		Body: []string{
			"A branch is a 41-byte file containing one commit id; committing rewrites it to point at the new commit. HEAD usually names a branch (\"ref: refs/heads/main\"), and \"detached HEAD\" means it holds a commit id directly. Nothing is copied when you create a branch, which is why branching in git is instant.",
		},
	},
}
