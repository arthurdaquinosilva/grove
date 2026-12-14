package ui

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

func gitCmd(args ...string) repo.Command { return repo.Command{Args: args} }

// rev is how a ref goes into a command: its name, or its commit when the
// name could be read as an option or would not show as it is.
func rev(name, id string) string {
	if name == "" || strings.HasPrefix(name, "-") || repo.Clean(name) != name {
		return id
	}
	return name
}

// currentRef is the current branch's ref, or nil when HEAD is detached.
func (m Model) currentRef() *git.Ref {
	for i, r := range m.refs {
		if r.Kind == git.Branch && r.Short == m.info.Branch {
			return &m.refs[i]
		}
	}
	return nil
}

// defaultRemote is origin, or the only remote, or "".
func (m Model) defaultRemote() string {
	for _, r := range m.remotes {
		if r.Name == "origin" {
			return "origin"
		}
	}
	if len(m.remotes) > 0 {
		return m.remotes[0].Name
	}
	return ""
}

// previewRun opens "What will this do?" for op on t; enter runs cmds.
func (m Model) previewRun(op plan.Op, t plan.Target, note string, cmds ...repo.Command) (Model, tea.Cmd) {
	m.plan = &planView{op: op, loading: true, run: cmds, note: note}
	return m, m.loadPlan(op, t)
}

// push pushes the current branch, as lazygit's P: setting an upstream
// first if it has none, and offering a force push (previewed) when the
// remote has commits the branch lacks.
func (m Model) push() (Model, tea.Cmd) {
	b := m.info.Branch
	if b == "" {
		m.setNote("HEAD is detached: check out a branch to push it", true)
		return m, nil
	}
	r := m.currentRef()
	if r == nil || r.Upstream == "" {
		remote := m.defaultRemote()
		if remote == "" {
			m.setNote("no remote to push to: add one in Branches › Remotes (n)", true)
			return m, nil
		}
		return m.ask("Push to new upstream (remote branch)", remote+" "+b, func(m Model, s string) (Model, tea.Cmd) {
			f := strings.Fields(s)
			if len(f) != 2 {
				m.setNote("give a remote and a branch name: origin "+b, true)
				return m, nil
			}
			return m.run("pushed "+b+" to "+f[0]+"/"+f[1], gitCmd("push", "--set-upstream", f[0], "HEAD:refs/heads/"+f[1]))
		})
	}
	if r.Track.Behind > 0 {
		up := repo.Clean(r.Upstream)
		return m.openMenu(fmt.Sprintf("%s has %s %s lacks", up, plural(r.Track.Behind, "commit", "commits"), b),
			menuItem{widget.MenuItem{Key: "f", Label: "Force push", Danger: true,
				Desc: "git push --force-with-lease: shows what the remote would lose first"},
				func(m Model) (Model, tea.Cmd) {
					return m.previewRun(plan.ForcePush, plan.Target{}, "force-pushed "+b, gitCmd("push", "--force-with-lease"))
				}},
			menuItem{widget.MenuItem{Key: "p", Label: "Pull first", Desc: "git pull: bring those commits in, then push"},
				func(m Model) (Model, tea.Cmd) { return m.pull() }},
			menuItem{widget.MenuItem{Key: "esc", Label: "Cancel"}, nil},
		)
	}
	return m.run("pushed "+b, gitCmd("push"))
}

func (m Model) pull() (Model, tea.Cmd) {
	r := m.currentRef()
	switch {
	case m.info.Branch == "":
		m.setNote("HEAD is detached: check out a branch to pull into it", true)
		return m, nil
	case r == nil || r.Upstream == "":
		m.setNote(m.info.Branch+" has no upstream to pull from: set one in Branches (u)", true)
		return m, nil
	}
	up := m.refNamed(git.Remote, r.Upstream)
	if st := m.status; up == nil || st == nil || !st.HasAB || st.Ahead == 0 || st.Behind == 0 {
		// Nothing to pull yet, or a fast-forward: nothing is rewritten
		// and no merge commit is made, so there is nothing to preview.
		return m.run("pulled "+repo.Clean(r.Upstream), gitCmd("pull", "--no-edit"))
	}
	// Diverged: git pull merges, or rebases (pull.rebase), or refuses
	// (pull.ff=only). Read which, then preview it.
	m.plan = &planView{op: plan.Merge, loading: true, pull: true, note: "pulled " + repo.Clean(r.Upstream),
		run: []repo.Command{gitCmd("pull", "--no-edit")}}
	src, branch, t := m.src, m.info.Branch, plan.Target{Name: up.Short, Commit: up.Commit}
	return m, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		msg := pullModeMsg{target: t}
		rebase, err := src.Config(c, "branch."+branch+".rebase")
		if err == nil && rebase == "" {
			rebase, err = src.Config(c, "pull.rebase")
		}
		msg.rebase, msg.err = rebase != "" && rebase != "false", err
		if !msg.rebase && msg.err == nil {
			ff, err := src.Config(c, "pull.ff")
			msg.ffOnly, msg.err = ff == "only", err
		}
		return msg
	}
}

// refNamed is the ref of kind k whose short name is short, or nil.
func (m Model) refNamed(k git.RefKind, short string) *git.Ref {
	for i := range m.refs {
		if m.refs[i].Kind == k && m.refs[i].Short == short {
			return &m.refs[i]
		}
	}
	return nil
}

// pullModeMsg says how git pull would join a diverged branch.
type pullModeMsg struct {
	target         plan.Target
	rebase, ffOnly bool
	err            error
}

func (m Model) applyPullMode(msg pullModeMsg) (Model, tea.Cmd) {
	if m.plan == nil || !m.plan.pull || !m.plan.loading {
		return m, nil
	}
	switch {
	case msg.err != nil:
		m.plan.err, m.plan.loading = msg.err, false
		return m, nil
	case msg.ffOnly:
		m.plan = nil
		m.setNote("pull.ff is only, and "+m.info.Branch+" and "+repo.Clean(msg.target.Name)+" have diverged: git pull would refuse. Rebase onto it, or merge it, in Branches", true)
		return m, nil
	case msg.rebase:
		m.plan.op = plan.Rebase
		m.plan.run = []repo.Command{gitCmd("pull", "--rebase")}
	default:
		m.plan.run = []repo.Command{gitCmd("pull", "--no-rebase", "--no-edit")}
	}
	return m, m.loadPlan(m.plan.op, msg.target)
}

func (m Model) fetch(remote string) (Model, tea.Cmd) {
	if len(m.remotes) == 0 {
		m.setNote("no remotes to fetch from", true)
		return m, nil
	}
	if remote == "" {
		return m.run("fetched every remote", gitCmd("fetch", "--all"))
	}
	return m.run("fetched "+remote, gitCmd("fetch", remote))
}

// Undo and redo walk the reflog as lazygit does. grove marks its own
// moves with GIT_REFLOG_ACTION, so an undo skips what was already undone
// and a redo undoes an undo.
const (
	undoAction = "[grove undo]"
	redoAction = "[grove redo]"
)

// movingFrom reads "moving from A to B".
func movingFrom(msg string) (from, to string, ok bool) {
	rest, ok := strings.CutPrefix(msg, "moving from ")
	if !ok {
		return "", "", false
	}
	return strings.Cut(rest, " to ")
}

func (m Model) undo() (Model, tea.Cmd) {
	skip := 0
	for i := 0; i < len(m.reflog); i++ {
		e := m.reflog[i]
		switch {
		case e.Action == undoAction:
			skip++
			continue
		case e.Action == redoAction:
			skip--
			continue
		}
		// A rebase leaves one entry per step: undo it whole.
		end := i
		if strings.HasPrefix(e.Action, "rebase") && !strings.Contains(e.Action, "(start)") {
			for end < len(m.reflog)-1 && !strings.Contains(m.reflog[end].Action, "(start)") {
				end++
			}
		}
		if skip > 0 {
			skip--
			i = end
			continue
		}
		if end+1 >= len(m.reflog) {
			break
		}
		return m.moveHead(e, m.reflog[end+1], undoAction, "undo")
	}
	m.setNote("nothing to undo: the reflog has no earlier place for HEAD", true)
	return m, nil
}

func (m Model) redoKey() (Model, tea.Cmd) {
	skip := 0
	for i, e := range m.reflog {
		switch e.Action {
		case redoAction:
			skip++
			continue
		case undoAction:
			if skip > 0 {
				skip--
				continue
			}
			if i+1 < len(m.reflog) {
				return m.moveHead(e, m.reflog[i+1], redoAction, "redo")
			}
		}
		break
	}
	m.setNote("nothing to redo", true)
	return m, nil
}

// moveHead takes HEAD back to where it was before entry e: by checking
// out the branch e moved from, or by a hard reset to before's commit,
// previewed.
func (m Model) moveHead(e, before git.ReflogEntry, action, verb string) (Model, tea.Cmd) {
	what := e.Action
	if e.Message != "" {
		what += ": " + e.Message
	}
	what = repo.Clean(what)
	if strings.HasPrefix(e.Action, "checkout") || e.Action == undoAction || e.Action == redoAction {
		if from, to, ok := movingFrom(e.Message); ok {
			env := "GIT_REFLOG_ACTION=" + action + ": moving from " + to + " to " + from
			c := repo.Command{Args: []string{"checkout", rev(from, before.ID)}, Env: []string{env}}
			return m.confirm(fmt.Sprintf("%s %q: check out %s?", capital(verb), cut(what, 50), repo.Clean(from)), func(m Model) (Model, tea.Cmd) {
				return m.run(verb+": checked out "+repo.Clean(from), c)
			})
		}
	}
	c := repo.Command{Args: []string{"reset", "--hard", before.ID}, Env: []string{"GIT_REFLOG_ACTION=" + action}}
	return m.previewRun(plan.Reset, plan.Target{Name: git.Short(before.ID), Commit: before.ID}, verb+": "+cut(what, 60), c)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// inProgressMenu offers continue, abort and skip for the operation that
// stopped: lazygit's m.
func (m Model) inProgressMenu() (Model, tea.Cmd) {
	op := map[string]string{"rebasing": "rebase", "merging": "merge", "cherry-picking": "cherry-pick", "reverting": "revert"}[m.info.State]
	if op == "" {
		if m.info.State == "bisecting" {
			return m.bisectMenu("")
		}
		return m, nil
	}
	_, _, _, conflicts := m.counts()
	cont := menuItem{widget.MenuItem{Key: "c", Label: "Continue", Desc: "git " + op + " --continue"},
		func(m Model) (Model, tea.Cmd) {
			return m.run("continued the "+op, gitCmd(op, "--continue"))
		}}
	if op == "merge" {
		cont.Desc = "git commit --no-edit: record the merge"
		cont.do = func(m Model) (Model, tea.Cmd) { return m.run("merged", gitCmd("commit", "--no-edit")) }
	}
	if conflicts > 0 {
		cont.Disabled = fmt.Sprintf("%s still in conflict: resolve and stage %s first (Changes)", plural(conflicts, "file is", "files are"), map[bool]string{true: "it", false: "them"}[conflicts == 1])
	}
	items := []menuItem{cont,
		{widget.MenuItem{Key: "a", Label: "Abort", Danger: true, Desc: "git " + op + " --abort: back to where it started"},
			func(m Model) (Model, tea.Cmd) { return m.run("aborted the "+op, gitCmd(op, "--abort")) }},
	}
	if op != "merge" {
		items = append(items, menuItem{widget.MenuItem{Key: "s", Label: "Skip this commit", Desc: "git " + op + " --skip: leave the commit out"},
			func(m Model) (Model, tea.Cmd) { return m.run("skipped a commit", gitCmd(op, "--skip")) }})
	}
	return m.openMenu(capital(m.info.State), items...)
}

// shellCommand runs line in the user's shell in dir, then waits for enter
// so its output can be read before grove comes back.
func shellCommand(dir, line string) (*exec.Cmd, error) {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	cmd := exec.Command(sh, "-c", line+"\nprintf '\\n[press enter to return to grove] '; read _")
	cmd.Dir = dir
	return cmd, nil
}

// edit opens path in the user's editor, as git would choose it.
func (m Model) edit(path string, line int) (Model, tea.Cmd) {
	c, cancel := ctx()
	editor, err := m.src.Editor(c)
	cancel()
	if err != nil {
		m.setNote(err.Error(), true)
		return m, nil
	}
	abs := filepath.Join(m.info.Root, path)
	args := []string{"-c", editor + ` "$@"`, "editor", abs}
	if line > 0 && isVi(editor) {
		args = []string{"-c", editor + ` "$@"`, "editor", fmt.Sprintf("+%d", line), abs}
	}
	cmd := exec.Command("sh", args...)
	cmd.Dir = m.info.Root
	m.running = "editing " + path
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return opMsg{entries: []logEntry{{at: m.now(), cmd: editor + " " + path, out: "(ran in the terminal)", err: err}}, err: err}
	})
}

func isVi(editor string) bool {
	b := filepath.Base(strings.Fields(editor + " x")[0])
	return b == "vi" || b == "vim" || b == "nvim" || b == "nano" || b == "emacs" || b == "hx" || b == "kak"
}

// open opens a path or URL with the system's opener.
func (m Model) open(target string) (Model, tea.Cmd) {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	if err := exec.Command(opener, target).Start(); err != nil {
		m.setNote("cannot open: "+err.Error(), true)
		return m, nil
	}
	m.setNote("opened "+cut(target, 60), false)
	return m, nil
}

// copyText puts text on the system clipboard.
func (m Model) copyText(what, text string) (Model, tea.Cmd) {
	var tools [][]string
	switch runtime.GOOS {
	case "darwin":
		tools = [][]string{{"pbcopy"}}
	default:
		tools = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, t := range tools {
		if _, err := exec.LookPath(t[0]); err != nil {
			continue
		}
		cmd := exec.Command(t[0], t[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			m.setNote("copied "+what, false)
			return m, nil
		}
	}
	m.setNote("no clipboard tool found (pbcopy, wl-copy, xclip or xsel)", true)
	return m, nil
}

// webURL turns a remote URL into the repository's web page, for GitHub,
// GitLab, Bitbucket and similar hosts: git@host:owner/repo.git and
// https://host/owner/repo.git both give https://host/owner/repo.
func webURL(remote string) (string, error) {
	r := strings.TrimSuffix(strings.TrimSpace(remote), ".git")
	switch {
	case strings.HasPrefix(r, "http://"), strings.HasPrefix(r, "https://"), strings.HasPrefix(r, "ssh://"):
		u, err := url.Parse(r)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("cannot read the remote URL %q", remote)
		}
		return "https://" + u.Hostname() + strings.TrimSuffix(u.Path, "/"), nil
	case strings.Contains(r, ":") && !strings.Contains(r, "://"):
		hostPart, path, _ := strings.Cut(r, ":")
		if i := strings.LastIndexByte(hostPart, '@'); i >= 0 {
			hostPart = hostPart[i+1:]
		}
		if hostPart == "" || path == "" {
			break
		}
		return "https://" + hostPart + "/" + strings.TrimPrefix(path, "/"), nil
	}
	return "", fmt.Errorf("cannot tell the web page of %q", remote)
}

// remoteWeb is the web page of the remote the current branch tracks, or
// the default remote's.
func (m Model) remoteWeb() (string, error) {
	name := m.defaultRemote()
	if r := m.currentRef(); r != nil && r.Upstream != "" {
		if rem, _, ok := strings.Cut(r.Upstream, "/"); ok {
			name = rem
		}
	}
	for _, r := range m.remotes {
		if r.Name == name {
			return webURL(r.FetchURL)
		}
	}
	return "", errors.New("no remote to open")
}
