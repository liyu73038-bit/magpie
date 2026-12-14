package library

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/proc"
)

// projSave keeps a memory for the project dir is in.
func projSave(t *testing.T, dir, text string) *memory.Memory {
	t.Helper()
	fakeGitRemotes(t)
	p := memory.ProjectOf(dir)
	kind, scope := memory.Procedure, memory.ScopeOf(p)
	m, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope}, memory.FromUser, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fakeGitRemotes has gitRemotes read a repository's .git/config as the
// tests make it by hand (gitInit), which real git takes for no repository
// at all. TestGitRemotesAsksGit has real git.
func fakeGitRemotes(t *testing.T) {
	was := gitRemotes
	gitRemotes = func(top string) (bool, error) {
		g, _ := gitOf(top)
		b, err := os.ReadFile(filepath.Join(g.Common, "config"))
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return strings.Contains(string(b), "[remote "), nil
	}
	t.Cleanup(func() { gitRemotes = was })
}

// tracks has gitTracks answer yes for every file, or no, for the test.
func tracks(t *testing.T, yes bool) {
	was := gitTracks
	gitTracks = func(string, string) bool { return yes }
	t.Cleanup(func() { gitTracks = was })
}

func memProblem(res *Result, what string) string {
	if res == nil {
		return ""
	}
	for _, p := range res.Problems {
		if p.What == what {
			return p.Error
		}
	}
	return ""
}

// A project's memories go into its own instructions file, after its
// text, and into no agent's user-wide file; the global ones go there.
func TestProjectMemoryInProjectFile(t *testing.T) {
	h, dir := instrProject(t)
	shared := "Be brief."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"codex"}}))
	setInstr(t, dir, "Use pnpm.", "claude")
	memSave(t, "Answer in Chinese.", memory.Preference, memory.Global)
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))

	got := read(t, filepath.Join(dir, "CLAUDE.md"))
	_, part, _, found := split(got)
	if !found || !strings.HasPrefix(part, "Use pnpm.\n\n## Project Memory\n") || !strings.Contains(part, "- Deploy with make ship.") {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	if strings.Contains(strings.ToLower(part), "magpie") {
		t.Errorf("the project's memory names magpie: %q", part)
	}
	if strings.Contains(part, "Answer in Chinese.") {
		t.Errorf("the global memories went into the project's file: %q", part)
	}
	codex := read(t, filepath.Join(h, ".codex/AGENTS.md"))
	if !strings.Contains(codex, "Answer in Chinese.") || strings.Contains(codex, "make ship") {
		t.Errorf("~/.codex/AGENTS.md = %q", codex)
	}
	if v := instrOf(t, dir); v.Instr != "Use pnpm." {
		t.Errorf("the project's text was changed: %q", v.Instr)
	}

	// a save shows only once published
	projSave(t, dir, "Never touch prod on Fridays.")
	ok(t)(changeInstructions(func(*Library) error { return nil }))
	if strings.Contains(read(t, filepath.Join(dir, "CLAUDE.md")), "Fridays") {
		t.Error("a memory not published yet is in the file")
	}
	ok(t)(PublishMemory(false))
	if !strings.Contains(read(t, filepath.Join(dir, "CLAUDE.md")), "Fridays") {
		t.Error("a published memory isn't in the file")
	}
}

// A project with memories and no text of its own still gets them; with
// neither, magpie's part, and a file it made, go.
func TestProjectMemoryWithoutText(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "", "claude")
	m := projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	f := filepath.Join(dir, "CLAUDE.md")
	_, part, _, found := split(read(t, f))
	if !found || !strings.HasPrefix(part, "## Project Memory\n") || !strings.Contains(part, "make ship") {
		t.Fatalf("CLAUDE.md = %q", read(t, f))
	}
	if _, err := memory.Forget(m.ID); err != nil {
		t.Fatal(err)
	}
	ok(t)(PublishMemory(false))
	gone(t, f)
}

// Memory switched off for the instructions takes the project's memories
// out of its file at once, its text staying; on, they are back.
func TestProjectMemoryFollowsNoMemory(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Use pnpm.", "claude")
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	f := filepath.Join(dir, "CLAUDE.md")
	ok(t)(SetMemoryInInstructions(false))
	if got := read(t, f); got != block("Use pnpm.")+"\n" {
		t.Fatalf("off: CLAUDE.md = %q", got)
	}
	ok(t)(SetMemoryInInstructions(true))
	if got := read(t, f); !strings.Contains(got, "make ship") || !strings.Contains(got, "Use pnpm.") {
		t.Fatalf("on: CLAUDE.md = %q", got)
	}
	// no agent picked: no file, memories or not
	ok(t)(ProjectInstructions(dir, ProjectInstr{Agents: &[]string{}}))
	gone(t, f)
}

// Memory that can't be read leaves the project's file as it is, and says
// so: unknown, not empty.
func TestProjectMemoryUnreadableLeavesTheFile(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Use pnpm.", "claude")
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	f := filepath.Join(dir, "CLAUDE.md")
	was := read(t, f)
	meta := filepath.Join(memory.Dir(), "meta.json")
	if err := os.WriteFile(meta, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(meta + ".bak")
	res, err := changeInstructions(func(*Library) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, f); got != was {
		t.Fatalf("unreadable memory changed the file:\n%q\nwas\n%q", got, was)
	}
	if memProblem(res, "project:instructions") == "" {
		t.Errorf("unreadable memory wasn't said: %+v", res.Problems)
	}
	if v := instrOf(t, dir); len(v.InstrFiles) != 1 {
		t.Errorf("the file's record was dropped: %+v", v.InstrFiles)
	}
}

// A file git tracks in a repository with a remote gets the project's
// text alone, said so; one it doesn't track, or in a repository with no
// remote, gets the memories too, whether magpie made it or not.
func TestProjectMemoryKeptFromPushedFiles(t *testing.T) {
	_, dir := instrProject(t)
	write(t, filepath.Join(dir, ".git", "config"), "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://github.com/u/app.git\n")
	write(t, filepath.Join(dir, "CLAUDE.md"), "# Ours\n")
	tracks(t, true)
	setInstr(t, dir, "Use pnpm.", "claude")
	projSave(t, dir, "Deploy with make ship.")
	res, err := PublishMemory(false)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "CLAUDE.md")
	if got := read(t, f); got != "# Ours\n\n"+block("Use pnpm.")+"\n" {
		t.Fatalf("tracked: CLAUDE.md = %q", got)
	}
	if why := memProblem(res, "project:memory"); !strings.Contains(why, "CLAUDE.md") {
		t.Errorf("keeping the memories out wasn't said: %+v", res)
	}
	tracks(t, false) // the file no longer git's: the next sync gives it them
	ok(t)(changeInstructions(func(*Library) error { return nil }))
	if got := read(t, f); !strings.Contains(got, "make ship") {
		t.Fatalf("untracked: CLAUDE.md = %q", got)
	}

	// no remote: tracked or not, the memories go in, git never asked
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n\tbare = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTracks = func(string, string) bool { t.Error("git was asked about a repository with no remote"); return true }
	ok(t)(changeInstructions(func(*Library) error { return nil }))
	if got := read(t, f); !strings.Contains(got, "make ship") {
		t.Fatalf("no remote: CLAUDE.md = %q", got)
	}
}

// The project's memories reach its worktrees' files too.
func TestProjectMemoryFollowsWorktrees(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Here.", "claude")
	wt := filepath.Join(filepath.Dir(dir), "app-wt")
	own := filepath.Join(dir, ".git", "worktrees", "app-wt")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
	write(t, filepath.Join(own, "commondir"), "../..\n")
	keepProjectTrees()
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	for _, f := range []string{filepath.Join(dir, "CLAUDE.md"), filepath.Join(wt, "CLAUDE.md")} {
		if got := read(t, f); !strings.Contains(got, "Here.") || !strings.Contains(got, "make ship") {
			t.Errorf("%s = %q", f, got)
		}
	}
}

// gitTracks asks git: a tracked file is yes, one it doesn't track no.
func TestGitTracksAsksGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := proc.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "none"), "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	write(t, filepath.Join(dir, "AGENTS.md"), "x\n")
	write(t, filepath.Join(dir, "CLAUDE.md"), "y\n")
	run("add", "AGENTS.md")
	run("commit", "-q", "-m", "a")
	if !gitTracks(dir, filepath.Join(dir, "AGENTS.md")) {
		t.Error("a tracked file read as untracked")
	}
	if gitTracks(dir, filepath.Join(dir, "CLAUDE.md")) {
		t.Error("an untracked file read as tracked")
	}
	if gitTracks(dir, filepath.Join(dir, "NEW.md")) {
		t.Error("a file not there read as tracked")
	}
}

// git runs real git in dir, kept from the user's own config.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := proc.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "none"), "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// gitRemotes asks git itself: a remote named in a file the repository's
// config includes (include.path) is one; a repository with none has
// none; a folder git can't read as one is unknown, never none.
func TestGitRemotesAsksGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "none"))
	gitRun(t, dir, "init", "-q")
	if has, err := gitRemotes(dir); err != nil || has {
		t.Fatalf("no remote: %v %v", has, err)
	}
	inc := filepath.Join(t.TempDir(), "remotes.gitconfig")
	write(t, inc, "[remote \"origin\"]\n\turl = https://github.com/u/app.git\n")
	gitRun(t, dir, "config", "include.path", filepath.ToSlash(inc))
	if has, err := gitRemotes(dir); err != nil || !has {
		t.Fatalf("a remote from include.path: %v %v", has, err)
	}
	if _, err := gitRemotes(filepath.Join(dir, "missing")); err == nil {
		t.Error("a folder that isn't there read as having no remote")
	}
}

// A repository whose remote git can't tell keeps the memories out of its
// files, said so.
func TestProjectMemoryUnknownRemoteKeepsThemOut(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Use pnpm.", "claude")
	projSave(t, dir, "Deploy with make ship.")
	gitRemotes = func(string) (bool, error) { return false, errors.New("git timed out") }
	res, err := PublishMemory(false)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); strings.Contains(got, "make ship") || !strings.Contains(got, "Use pnpm.") {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	if why := memProblem(res, "project:memory"); !strings.Contains(why, "git timed out") {
		t.Errorf("not said: %+v", res)
	}
}

// A link in the project to a file git tracks in a repository with a
// remote is that file: no memories go into it.
func TestProjectMemoryKeptFromALinkToATrackedFile(t *testing.T) {
	_, dir := instrProject(t)
	write(t, filepath.Join(dir, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/u/app.git\n")
	rules := filepath.Join(dir, "docs", "rules.md")
	write(t, rules, "# Rules\n")
	if err := os.Symlink(rules, filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	projSave(t, dir, "Deploy with make ship.")
	gitTracks = func(_, abs string) bool { return filepath.Base(abs) == "rules.md" }
	setInstrAllowing(t, dir, "Use pnpm.", "claude")
	res, err := PublishMemory(false)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, rules); strings.Contains(got, "make ship") {
		t.Fatalf("the tracked file got the memories: %q", got)
	}
	if why := memProblem(res, "project:memory"); !strings.Contains(why, "CLAUDE.md") {
		t.Errorf("not said: %+v", res)
	}
}

// setInstr, its problems allowed.
func setInstrAllowing(t *testing.T, dir, text string, agents ...string) {
	t.Helper()
	if _, err := ProjectInstructions(dir, ProjectInstr{Text: &text, Agents: &agents}); err != nil {
		t.Fatal(err)
	}
}

// A project file that is, by a hard link, an agent's user-wide file gets
// nothing: the project's memories never reach every project through it.
func TestProjectMemoryNotThroughAHardLinkToAGlobalFile(t *testing.T) {
	h, dir := instrProject(t)
	global := filepath.Join(h, ".claude", "CLAUDE.md")
	write(t, global, "# Mine\n")
	if err := os.Link(global, filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Skip("no hard links here:", err)
	}
	projSave(t, dir, "Deploy with make ship.")
	setInstrAllowing(t, dir, "Use pnpm.", "claude")
	res, err := PublishMemory(false)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, global); got != "# Mine\n" {
		t.Fatalf("the user-wide file was written: %q", got)
	}
	if why := memProblem(res, "project:instructions"); !strings.Contains(why, "user-wide") {
		t.Errorf("not said: %+v", res)
	}
}

// What the user edited in magpie's part stays when only the project's
// memories change, said so, and is written over (kept aside first) once
// the project's text changes.
func TestProjectMemoryKeepsAnEditedPart(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Use pnpm.", "claude")
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	f := filepath.Join(dir, "CLAUDE.md")
	edited := strings.Replace(read(t, f), "Use pnpm.", "Use pnpm, always.", 1)
	write(t, f, edited)
	projSave(t, dir, "Never touch prod on Fridays.")
	res, err := PublishMemory(false)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, f); got != edited {
		t.Fatalf("the edit was written over: %q", got)
	}
	if why := memProblem(res, "project:memory"); !strings.Contains(why, "edited") {
		t.Errorf("not said: %+v", res)
	}
	setInstr(t, dir, "Use yarn.", "claude")
	if got := read(t, f); !strings.Contains(got, "Use yarn.") || !strings.Contains(got, "Fridays") {
		t.Fatalf("the project's text changed, not written: %q", got)
	}
	// the edited file was kept aside before it was written over
	found := false
	filepath.WalkDir(BackupDir(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) == "CLAUDE.md" {
			if b, _ := os.ReadFile(p); string(b) == edited {
				found = true
			}
		}
		return nil
	})
	if !found {
		t.Error("the edited file wasn't kept aside before it was written over")
	}
}

// A file of the project's memories alone, its part edited, isn't
// removed when memory is switched off: what the user wrote stays.
func TestProjectMemoryOffKeepsAnEditedFile(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "", "claude")
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	f := filepath.Join(dir, "CLAUDE.md")
	edited := strings.Replace(read(t, f), "Deploy with make ship.", "Deploy with make ship, then tag.", 1)
	write(t, f, edited)
	res, err := SetMemoryInInstructions(false)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, f); got != edited {
		t.Fatalf("an edited file was emptied or removed: %q", got)
	}
	if why := memProblem(res, "project:instructions"); !strings.Contains(why, "edited") {
		t.Errorf("not said: %+v", res)
	}
}

// A project's folder that can't be reached while its files hold the
// memories is said so: they are neither updated nor taken out.
func TestProjectMemoryUnreachedFolderSaid(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Use pnpm.", "claude")
	projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	away := dir + "-away"
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Rename(away, dir) })
	res, err := SetMemoryInInstructions(false)
	if err != nil {
		t.Fatal(err)
	}
	if why := memProblem(res, "project:memory"); !strings.Contains(why, "can't be reached") {
		t.Errorf("not said: %+v", res)
	}
}

// A folder no longer a worktree of the project's repository, and a
// worktree the project is kept from (MainOnly), get none of its new
// memories.
func TestProjectMemoryOnlyInWorktreesThatFollow(t *testing.T) {
	for _, c := range []string{"stale", "main-only"} {
		t.Run(c, func(t *testing.T) {
			_, dir := instrProject(t)
			setInstr(t, dir, "Here.", "claude")
			wt := filepath.Join(filepath.Dir(dir), "app-wt")
			own := filepath.Join(dir, ".git", "worktrees", "app-wt")
			write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
			write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
			write(t, filepath.Join(own, "commondir"), "../..\n")
			keepProjectTrees()
			projSave(t, dir, "Deploy with make ship.")
			ok(t)(PublishMemory(false))
			wf := filepath.Join(wt, "CLAUDE.md")
			if got := read(t, wf); !strings.Contains(got, "make ship") {
				t.Fatalf("the worktree before: %q", got)
			}
			switch c {
			case "stale":
				// git forgets the worktree; the folder stays, records and all
				if err := os.RemoveAll(own); err != nil {
					t.Fatal(err)
				}
			case "main-only":
				if err := changeLib(func(l *Library) { l.project(dir).MainOnly = true }); err != nil {
					t.Fatal(err)
				}
			}
			projSave(t, dir, "Never touch prod on Fridays.")
			res, err := PublishMemory(false)
			if err != nil {
				t.Fatal(err)
			}
			if got := read(t, filepath.Join(dir, "CLAUDE.md")); !strings.Contains(got, "Fridays") {
				t.Fatalf("the project's own file: %q", got)
			}
			got, _ := os.ReadFile(wf)
			if strings.Contains(string(got), "Fridays") {
				t.Fatalf("%s: the worktree got the new memory: %q", c, got)
			}
			if c == "stale" && !strings.Contains(memProblem(res, "project:memory"), "no longer a worktree") {
				t.Errorf("not said: %+v", res)
			}
			if c == "main-only" && strings.Contains(string(got), "make ship") {
				t.Errorf("kept from the project, the worktree keeps its memories: %q", got)
			}
		})
	}
}

// changeLib changes the library as saved, writing nothing anywhere.
func changeLib(f func(l *Library)) error {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return err
	}
	f(l)
	return l.save()
}
