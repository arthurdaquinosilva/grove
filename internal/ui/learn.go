package ui

import "github.com/arthurdaquinosilva/tuikit/learn"

// topics explain what grove shows and does. Each names its exact source, so a
// curious reader can go and look.
var topics = []learn.Topic{
	{
		Title:  "Git is a key-value store of four kinds of object",
		Source: ".git/objects · git cat-file -p <id>",
		Body: []string{
			"Everything git keeps is an object named by the hash of its contents: a blob is a file's bytes, a tree is a directory listing (names pointing at blobs and other trees), a commit points at one tree plus its parent commits, author and message, and a tag names a commit. Change one byte of a file and its blob gets a new name, so every tree above it and the commit do too. That is why a commit id pins down the entire project, history included.",
			"The Graph view's side panel shows a commit exactly as git stores it: select one and read its tree, parents, author and committer lines. Nothing else is in it: the diff you see in git show is computed on the fly by comparing its tree with its parent's.",
		},
	},
	{
		Title:  "Why a rebased commit gets a new id",
		Source: "git cat-file -p HEAD · the parent line",
		Body: []string{
			"A commit's id is the SHA-1 (or SHA-256) of its text, and that text names its parent. Replaying a commit onto a different base changes the parent line, so the hash changes, even when the files and message are identical. The old commit is not edited, because objects never are: a new one is written, the branch is moved to it, and the old one is left behind.",
			"That is what the \"What will this do?\" preview shows as + (new) and × (no longer reachable).",
		},
	},
	{
		Title:  "Branches are just files holding a commit id",
		Source: ".git/HEAD · .git/refs/heads/ · .git/packed-refs",
		Body: []string{
			"A branch is a 41-byte file containing one commit id; committing rewrites it to point at the new commit. HEAD usually names a branch (\"ref: refs/heads/main\"), and \"detached HEAD\" means it holds a commit id directly. Nothing is copied when you create a branch, which is why branching in git is instant.",
			"Repositories with many refs pack them into one file, .git/packed-refs, and git reads both. Remote-tracking branches (origin/main) live under refs/remotes and only move when you fetch.",
		},
	},
	{
		Title:  "Ahead and behind",
		Source: "git for-each-ref --format=%(ahead-behind:HEAD) · git rev-list --left-right --count A...B",
		Body: []string{
			"\"main is 2 ahead, 1 behind origin/main\" counts commits: 2 reachable from main but not from origin/main, and 1 the other way round. git finds them by walking parents from both tips until the walks meet at their merge base.",
			"The counts compare with your last fetch, not the server: origin/main is a local copy. git fetch updates it; then the numbers are current.",
		},
	},
	{
		Title:  "The index: what the next commit will be",
		Source: ".git/index · git ls-files --stage",
		Body: []string{
			"Between HEAD (the last commit) and your work tree sits the index, a binary file listing every tracked path with the blob id, mode and timestamps of its staged version. git add writes the file's bytes as a blob and points the index entry at it; git commit turns the index into trees and a commit, without looking at the work tree at all.",
			"That is why a file can be staged and unstaged at once: the index holds one version and the work tree a newer one. The Changes view shows all three blob ids side by side. Staging a hunk writes a new blob made of the index version plus that one hunk (git apply --cached).",
		},
	},
	{
		Title:  "Why git status is slow on huge repositories",
		Source: "git status · core.fsmonitor · core.untrackedCache",
		Body: []string{
			"To find changed files git compares each index entry's saved size and modification time with the file's current ones (one lstat per file), and only hashes files whose stat data differs. To find untracked files it must read every directory not ignored. With a million files that is a million system calls on every git status.",
			"core.fsmonitor lets a file-system watcher tell git what changed since last time, and core.untrackedCache remembers directory listings; together they cut the work to what actually changed. grove asks git status with GIT_OPTIONAL_LOCKS=0, so its background refresh never takes the index lock away from your own commands.",
		},
	},
	{
		Title:  "The reflog: how lost commits are found",
		Source: ".git/logs/HEAD · git reflog",
		Body: []string{
			"Every time HEAD moves, git appends a line to .git/logs/HEAD: the old id, the new id, who, when and why (\"reset: moving to HEAD~1\"). Branches have their own logs under .git/logs/refs. A commit you reset away or rebased past is still in the object store, and its reflog line still names it.",
			"grove marks with × the entries no branch or tag reaches any more (git rev-list --stdin --not --all), which are the ones you would lose. Unreachable entries expire after 30 days (gc.reflogExpireUnreachable), and git gc then deletes their objects. Until then, a branch at the commit (b) brings it back for good.",
		},
	},
	{
		Title:  "How merge-base works",
		Source: "git merge-base A B",
		Body: []string{
			"The merge base of two commits is their best common ancestor: the newest commit both histories contain. git walks parents from both sides at once, in date order, painting commits as reachable from A, from B, or both, and stops when every commit left to visit is painted both.",
			"Merges diff each side against the merge base, rebase replays the commits after it, and ahead/behind counts are what lies between it and each tip. The previews in grove draw both histories down to it.",
		},
	},
	{
		Title:  "Packfiles: why .git is smaller than your project",
		Source: ".git/objects/pack/*.pack · git count-objects -v · git verify-pack -v",
		Body: []string{
			"New objects are written loose, one zlib-compressed file each under .git/objects/ab/cdef…. Periodically (git gc, or on push and fetch) git packs them into a packfile: one file holding many objects, most of them stored as a delta against a similar object, often the previous version of the same file. An index (.idx) beside it finds any object by id with a binary search.",
			"Delta chains are why a history of a thousand small edits takes little more space than the file itself, and why cloning is one stream rather than millions of files.",
		},
	},
	{
		Title:  "Detached HEAD",
		Source: ".git/HEAD",
		Body: []string{
			"When .git/HEAD holds a commit id instead of \"ref: refs/heads/…\", HEAD is detached: commits you make move HEAD alone, and no branch follows them. As soon as you check out something else, nothing reaches them but the reflog. grove shows a detached HEAD in yellow; git switch -c <name> turns where you are into a branch.",
		},
	},
	{
		Title:  "How squash, reword and drop are done",
		Source: "git rebase -i · .git/rebase-merge/git-rebase-todo",
		Body: []string{
			"Commits cannot be edited, so every change to an old commit is a rebase: git checks out the commit below the oldest one involved and replays the rest from a to-do list, one line each (pick, squash, fixup, reword, edit, drop). git normally opens the list in your editor; grove writes it instead, through GIT_SEQUENCE_EDITOR, so squash (s) is exactly \"pick A, squash B\" and git does the rest. The command log (@) shows each to-do list grove wrote.",
			"A fixup! commit (F) is a note to do this later: its message names the commit it belongs to, and git rebase -i --autosquash (S) moves it under that commit and folds it in. Amending into an old commit (A) is the two steps at once.",
			"Every replayed commit is new, so everything above the change gets a new id; the old ones are only in the reflog afterwards. That is also why undo (z) works: it moves the branch back to where the reflog says it was.",
		},
	},
	{
		Title:  "The stash is a commit",
		Source: "refs/stash · git log -g refs/stash · git show stash@{0}",
		Body: []string{
			"git stash records the work tree and the index as commits that no branch reaches: one whose tree is the index, and one whose tree is the work tree with HEAD and that index commit as parents (a third holds untracked files with -u). refs/stash points at the newest, and its reflog keeps the rest: stash@{1} is simply refs/stash's previous value, which is why dropping one renumbers the others.",
			"Apply (space in the Stash view) merges those changes into the work tree and keeps the entry; pop (g) drops it when the apply succeeds. A dropped stash is unreachable but still in the object store until gc, and git fsck --unreachable can find it.",
		},
	},
	{
		Title:  "Worktrees: one repository, several checkouts",
		Source: "git worktree list --porcelain · .git/worktrees/<name>/ · the .git file in a worktree",
		Body: []string{
			"git worktree add makes another directory with a branch checked out, without cloning: it shares the first one's objects and refs, so a commit made in either is in both at once. What each worktree has of its own is what describes a checkout: HEAD, the index, and a few per-worktree refs, kept under .git/worktrees/<name>/. The new directory's .git is not a directory but a one-line file pointing there (gitdir: …).",
			"Because the branches are shared, git refuses to check out a branch that another worktree has checked out: two index files would be building on one branch at once. Removing a worktree (d in Branches › Worktrees) deletes its directory and its entry; if a directory was deleted by hand, prune clears the entry git kept for it.",
		},
	},
	{
		Title:  "Submodules are a commit id in the tree",
		Source: "git ls-files -s (mode 160000) · .gitmodules · .git/modules/<name>/",
		Body: []string{
			"A submodule is not its files: the superproject's tree records one entry of mode 160000, a gitlink, holding the commit id of another repository. .gitmodules says where that repository is cloned from and to which path. git submodule update --init clones it (its .git directory lives in .git/modules/<name>/) and checks out exactly the recorded commit, which leaves the submodule on a detached HEAD.",
			"When the submodule's HEAD moves (you commit or check out something in it), the superproject sees its gitlink differ and shows the path as modified; committing that in the superproject records the new id. Branches › Submodules shows both: the commit recorded and the one checked out.",
		},
	},
	{
		Title:  "A custom patch is a diff that git apply takes",
		Source: "git apply --index · git apply --reverse · .git/grove/ (the patches grove wrote)",
		Body: []string{
			"Picking lines in a commit's diff (space, a) builds a patch of only those lines. A hunk's header, @@ -8,6 +8,7 @@, counts the lines each side has, so grove counts them again: an unpicked removal becomes context (the line stays), an unpicked addition is left out, and every start line after it moves. git apply checks each hunk against the file and refuses rather than guess.",
			"Removing the patch from its commit (ctrl+p, d) is a rebase that stops at the commit, applies the patch in reverse to it and the index, amends, and replays the rest; moving it to a new commit applies it forward again and commits it after. The patch file is kept in .git/grove/ so a rebase that stops on a conflict can still finish it.",
		},
	},
	{
		Title:  "Rebasing only some commits: --onto, and many edits at once",
		Source: "git rebase --onto <new base> <old base> · git rebase -i · .git/rebase-merge/git-rebase-todo",
		Body: []string{
			"git rebase X replays the commits HEAD has and X lacks. git rebase --onto X B replays only the ones above B, the commits B does not reach, and leaves B and everything below it behind. That is how a branch started on top of another one moves without taking the other's commits along: mark the last commit it should not take (B in the Graph), then r on the branch to move to.",
			"Planning several edits at once (i) is a single git rebase -i: grove writes the to-do list from your plan, one line per commit, oldest first, and git works through it. A reword is a pick followed by exec git commit --amend --file=…, the message waiting in .git/grove/, so each reworded commit gets its own message and no editor opens.",
		},
	},
}

func learnText(w int) string {
	return learn.Render("What grove shows, and where git keeps it.", topics, w)
}
