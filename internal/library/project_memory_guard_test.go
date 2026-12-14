package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/memory"
)

// A project file that is a hard link to another file in the project (one
// git may track and push under that name) gets the project's text and
// none of its memories, said so; git saying it tracks neither name
// doesn't let them through.
func TestProjectMemoryNotIntoAHardLinkInTheProject(t *testing.T) {
	_, dir := instrProject(t)
	tracks(t, false)
	rules := filepath.Join(dir, "docs", "rules.md")
	write(t, rules, "# Rules\n")
	if err := os.Link(rules, filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Skip("no hard links here:", err)
	}
	projSave(t, dir, "Deploy with make ship.")
	setInstrAllowing(t, dir, "Use pnpm.", "claude")
	res, err := PublishMemory(false)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, rules)
	if strings.Contains(got, "make ship") {
		t.Fatalf("the project's memories went into a hard link: %q", got)
	}
	if !strings.Contains(got, "Use pnpm.") {
		t.Errorf("the project's text is missing: %q", got)
	}
	if why := memProblem(res, "project:memory"); !strings.Contains(why, "hard link") {
		t.Errorf("not said: %+v", res)
	}
}

// A worktree's record left in the main repository's .git/worktrees whose
// folder is now a repository of its own is given nothing of the project:
// not its memories, nor its instructions in a full sync.
func TestProjectMemoryNotIntoAnotherRepositoryAtAWorktreesPlace(t *testing.T) {
	_, dir := instrProject(t)
	wt := filepath.Join(filepath.Dir(dir), "app-wt")
	own := filepath.Join(dir, ".git", "worktrees", "app-wt")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
	write(t, filepath.Join(own, "commondir"), "../..\n")
	gitInit(t, wt) // another repository took the folder
	keepProjectTrees()
	projSave(t, dir, "Deploy with make ship.")
	setInstrAllowing(t, dir, "Use pnpm.", "claude")
	if _, err := PublishMemory(false); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); !strings.Contains(got, "make ship") {
		t.Fatalf("the project's own file: %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(wt, "CLAUDE.md")); err == nil {
		t.Fatalf("the other repository was written: %q", b)
	}
}

// A project file kept with CRLF line ends goes through a memory added,
// changed, memory switched off and the project removed with no part
// taken for edited, and keeps its CRLF.
func TestProjectMemoryCRLFFileNotTakenForEdited(t *testing.T) {
	_, dir := instrProject(t)
	tracks(t, false)
	f := filepath.Join(dir, "AGENTS.md")
	write(t, f, "# Mine\r\n\r\nRun make test.\r\n")
	setInstr(t, dir, "Use pnpm.", "codex")
	crlf := func(when string) string {
		t.Helper()
		got := read(t, f)
		if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
			t.Fatalf("%s: a line end lost its CR: %q", when, got)
		}
		return got
	}
	crlf("text set")
	m := projSave(t, dir, "Deploy with make ship.")
	ok(t)(PublishMemory(false))
	if got := crlf("memory added"); !strings.Contains(got, "make ship") {
		t.Fatalf("memory added: %q", got)
	}
	text := "Deploy with make ship, then tag."
	if _, err := memory.Edit(m.ID, memory.Input{Text: &text}, true); err != nil {
		t.Fatal(err)
	}
	ok(t)(PublishMemory(false))
	if got := crlf("memory changed"); !strings.Contains(got, "then tag") {
		t.Fatalf("memory changed: %q", got)
	}
	ok(t)(SetMemoryInInstructions(false))
	if got := crlf("memory off"); strings.Contains(got, "make ship") || !strings.Contains(got, "Use pnpm.") {
		t.Fatalf("memory off: %q", got)
	}
	ok(t)(RemoveProject(dir, false))
	if got := read(t, f); got != "# Mine\r\n\r\nRun make test.\r\n" {
		t.Fatalf("project removed: %q", got)
	}
}

// Two projects of one folder name keep their files in a change's backup
// apart, neither over the other.
func TestProjectBackupsOfOneNameApart(t *testing.T) {
	sandbox(t)
	tracks(t, false)
	a := filepath.Join(t.TempDir(), "A", "app")
	b := filepath.Join(t.TempDir(), "B", "app")
	for _, d := range []string{a, b} {
		gitInit(t, d)
		ok(t)(AddProject(d))
		write(t, filepath.Join(d, "CLAUDE.md"), "# Mine in "+d+"\n")
		setInstr(t, d, "Use pnpm.", "claude")
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.kept = newBackups()
	for _, d := range []string{a, b} {
		if err := l.keepProjectFile(l.project(d), filepath.Join(d, "CLAUDE.md")); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{a, b} {
		got := read(t, filepath.Join(l.kept.dir, projectBackupGroup(d), "CLAUDE.md"))
		if !strings.Contains(got, "# Mine in "+d) {
			t.Errorf("%s's backup holds %q", d, got)
		}
	}
}

// An upgrade from a magpie that put the projects' memories into every
// agent's user-wide part: with no shared text and no global memories,
// that part, unedited (its hash on record), now holds nothing to give and
// is taken out by the next sync, not left for good as a lost library.
// One the user edited stays.
func TestOldMemoryOnlyPartTakenOutAfterUpgrade(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "as written", true: "edited"}[edited], func(t *testing.T) {
			h := sandbox(t)
			ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"codex"}}))
			old := "## Memory\n\nWhat is known from earlier conversations with the user.\n\nHow things are done:\n- Deploy with make ship."
			f := filepath.Join(h, ".codex", "AGENTS.md")
			write(t, f, "# Mine\n\n"+block(old)+"\n")
			if err := changeLib(func(l *Library) { l.applied("codex").Instructions, l.applied("codex").InstrHash = true, hash(old) }); err != nil {
				t.Fatal(err)
			}
			if edited {
				write(t, f, "# Mine\n\n"+block(old+"\n- Mine too.")+"\n")
			}
			if _, err := Sync(); err != nil {
				t.Fatal(err)
			}
			got := read(t, f)
			if edited != strings.Contains(got, blockBegin) {
				t.Fatalf("edited %v, after the sync: %q", edited, got)
			}
			if !strings.Contains(got, "# Mine") {
				t.Errorf("the user's own text went: %q", got)
			}
		})
	}
}

// A part that held shared instructions before "## Memory" is NOT a
// memory-only part: if the library's shared text is lost, auto sync must
// keep the part intact rather than wiping it under the upgrade branch.
func TestSharedAndMemoryPartNotWipedWhenLibraryLost(t *testing.T) {
	h := sandbox(t)
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"codex"}}))
	old := "# Global Rules\n\nAlways reply in Chinese.\n\n## Memory\n\nWhat is known from earlier conversations with the user.\n\nHow things are done:\n- Deploy with make ship."
	f := filepath.Join(h, ".codex", "AGENTS.md")
	write(t, f, "# Mine\n\n"+block(old)+"\n")
	if err := changeLib(func(l *Library) { l.applied("codex").Instructions, l.applied("codex").InstrHash = true, hash(old) }); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	got := read(t, f)
	if !strings.Contains(got, "Always reply in Chinese.") {
		t.Fatalf("shared instructions + memory part was wiped on lost library: %q", got)
	}
}
