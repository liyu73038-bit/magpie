package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// setExtra sets agents' own project instructions, failing only on an
// error: what a guard leaves alone is a problem the test reads.
func setExtra(t *testing.T, dir string, kv ...string) *Result {
	t.Helper()
	res, err := ProjectInstructions(dir, ProjectInstr{Extra: extraOf(kv...)})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func extraOf(kv ...string) map[string]*string {
	m := map[string]*string{}
	for i := 0; i+1 < len(kv); i += 2 {
		v := kv[i+1]
		m[kv[i]] = &v
	}
	return m
}

func extraProblem(res *Result, what string) string {
	for _, p := range res.Problems {
		if p.What == "project:"+what {
			return p.Error
		}
	}
	return ""
}

// Each agent that reads a folder of rules in a project by itself gets
// instructions of its own there (#9665): the whole file magpie's, with the
// front matter it needs to read it always, and nothing of the shared
// text's or its agents changed; taken out, the file and the folders magpie
// made for it go, and git never sees them.
func TestProjectInstructionsExtraEachAgentsFile(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir,
		"claude", "Claude only.\r\n",
		"agy", "Agy only.",
		"kiro-cli", "Kiro only.",
		"cursor", "  Cursor only.  ",
		"cline", "Cline only.",
		"copilot", "Copilot only.",
		"codebuddy", "CodeBuddy only.",
	)
	want := map[string]string{
		".claude/rules/magpie.md":                     "Claude only.\n",
		".agents/rules/magpie.md":                     "---\ntrigger: always_on\n---\n\nAgy only.\n",
		".kiro/steering/magpie.md":                    "Kiro only.\n",
		".cursor/rules/magpie.mdc":                    "---\nalwaysApply: true\n---\n\nCursor only.\n",
		".clinerules/magpie.md":                       "Cline only.\n",
		".github/instructions/magpie.instructions.md": "---\napplyTo: \"**\"\n---\n\nCopilot only.\n",
		".codebuddy/rules/magpie/RULE.mdc":            "---\nalwaysApply: true\n---\n\nCodeBuddy only.\n",
	}
	for rel, w := range want {
		if got := read(t, filepath.Join(dir, filepath.FromSlash(rel))); got != w {
			t.Errorf("%s = %q, want %q", rel, got, w)
		}
	}
	// nothing of the shared text: no AGENTS.md or CLAUDE.md, no agents picked
	gone(t, filepath.Join(dir, "AGENTS.md"))
	gone(t, filepath.Join(dir, "CLAUDE.md"))
	pv := instrOf(t, dir)
	if pv.Instr != "" || len(pv.InstrAgents) != 0 || len(pv.InstrFiles) != 0 {
		t.Errorf("the shared part changed: %q %v %v", pv.Instr, pv.InstrAgents, pv.InstrFiles)
	}
	if pv.InstrExtra["antigravity"] != "Agy only." || pv.InstrExtra["agy"] != "" || pv.InstrExtra["cursor"] != "Cursor only." || pv.InstrExtra["copilot"] != "Copilot only." || pv.InstrExtra["codebuddy"] != "CodeBuddy only." {
		t.Errorf("view: %v", pv.InstrExtra)
	}
	if got := strings.Join(pv.InstrExtraFiles, ","); got != ".agents/rules/magpie.md,.claude/rules/magpie.md,.clinerules/magpie.md,.codebuddy/rules/magpie/RULE.mdc,.cursor/rules/magpie.mdc,.github/instructions/magpie.instructions.md,.kiro/steering/magpie.md" {
		t.Errorf("files: %s", got)
	}
	g, _ := gitOf(dir)
	ex := read(t, filepath.Join(g.Common, "info", "exclude"))
	for rel := range want {
		if !strings.Contains(ex, "/"+rel+"\n") {
			t.Errorf("%s isn't in info/exclude:\n%s", rel, ex)
		}
	}
	// the shared text cleared leaves the agents' own
	setInstr(t, dir, "Shared.", "codex")
	setInstr(t, dir, "")
	if got := read(t, filepath.Join(dir, ".claude", "rules", "magpie.md")); got != "Claude only.\n" {
		t.Errorf("clearing the shared text took Claude's own: %q", got)
	}
	// a text changed is written again; one taken out goes with its folders
	setExtra(t, dir, "claude", "Claude, again.")
	if got := read(t, filepath.Join(dir, ".claude", "rules", "magpie.md")); got != "Claude, again.\n" {
		t.Errorf("rewritten = %q", got)
	}
	setExtra(t, dir, "claude", "", "antigravity", " ", "kiro-cli", "", "cursor", "", "cline", "", "copilot", "", "codebuddy", "")
	for _, d := range []string{".claude", ".agents", ".kiro", ".cursor", ".clinerules", ".github", ".codebuddy"} {
		gone(t, filepath.Join(dir, d))
	}
	if pv := instrOf(t, dir); len(pv.InstrExtra) != 0 || len(pv.InstrExtraFiles) != 0 {
		t.Errorf("after clearing: %v %v", pv.InstrExtra, pv.InstrExtraFiles)
	}
	if ex := read(t, filepath.Join(g.Common, "info", "exclude")); strings.Contains(ex, "magpie.md") || strings.Contains(ex, "magpie.instructions.md") || strings.Contains(ex, "RULE.mdc") {
		t.Errorf("info/exclude still lists them:\n%s", ex)
	}
}

// A body that starts with --- is given an empty front matter first, or
// the agent would take its first lines for one; agents with front matter
// keep theirs.
func TestProjectInstructionsExtraBodyLikeFrontMatter(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "---\nNot front matter.", "kiro-cli", "---\nNor this.", "antigravity", "---\nNor here.", "copilot", "---\nNor copilot.")
	if got, want := read(t, filepath.Join(dir, ".claude", "rules", "magpie.md")), "---\n---\n\n---\nNot front matter.\n"; got != want {
		t.Errorf("claude = %q, want %q", got, want)
	}
	if got, want := read(t, filepath.Join(dir, ".kiro", "steering", "magpie.md")), "---\n---\n\n---\nNor this.\n"; got != want {
		t.Errorf("kiro = %q, want %q", got, want)
	}
	if got, want := read(t, filepath.Join(dir, ".agents", "rules", "magpie.md")), "---\ntrigger: always_on\n---\n\n---\nNor here.\n"; got != want {
		t.Errorf("antigravity = %q, want %q", got, want)
	}
	if got, want := read(t, filepath.Join(dir, ".github", "instructions", "magpie.instructions.md")), "---\napplyTo: \"**\"\n---\n\n---\nNor copilot.\n"; got != want {
		t.Errorf("copilot = %q, want %q", got, want)
	}
}

// agy and antigravity are one agent's two names, one file: the same text
// by both is taken once, two different ones are refused (never one picked
// by a map's order), and a library that kept agy reads it as antigravity.
func TestProjectInstructionsExtraAgyIsAntigravity(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "agy", "Same.", "antigravity", "Same.")
	if pv := instrOf(t, dir); len(pv.InstrExtra) != 1 || pv.InstrExtra["antigravity"] != "Same." {
		t.Errorf("both names: %v", pv.InstrExtra)
	}
	for _, kv := range [][]string{{"agy", "One.", "antigravity", "Two."}, {"agy", "", "antigravity", "Two."}} {
		if _, err := ProjectInstructions(dir, ProjectInstr{Extra: extraOf(kv...)}); err == nil {
			t.Errorf("%v was taken", kv)
		}
	}
	if pv := instrOf(t, dir); pv.InstrExtra["antigravity"] != "Same." {
		t.Errorf("a refused change changed it: %v", pv.InstrExtra)
	}
	// nil by both names changes nothing; nil by one leaves the other's say
	ok(t)(ProjectInstructions(dir, ProjectInstr{Extra: map[string]*string{"agy": nil, "antigravity": nil}}))
	v := "Three."
	ok(t)(ProjectInstructions(dir, ProjectInstr{Extra: map[string]*string{"agy": nil, "antigravity": &v}}))
	if got := read(t, filepath.Join(dir, ".agents", "rules", "magpie.md")); got != "---\ntrigger: always_on\n---\n\nThree.\n" {
		t.Errorf("file = %q", got)
	}

	// a library.json with agy as the key
	p := path()
	raw := read(t, p)
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	for _, x := range doc["projects"].([]any) {
		m := x.(map[string]any)
		m["instrExtra"] = map[string]any{"agy": "Old key."}
	}
	b, _ := json.Marshal(doc)
	write(t, p, string(b))
	if pv := instrOf(t, dir); pv.InstrExtra["antigravity"] != "Old key." || len(pv.InstrExtra) != 1 {
		t.Errorf("agy read as %v", pv.InstrExtra)
	}
	ok(t)(Sync())
	if got := read(t, filepath.Join(dir, ".agents", "rules", "magpie.md")); got != "---\ntrigger: always_on\n---\n\nOld key.\n" {
		t.Errorf("file after an agy key = %q", got)
	}
}

// An agent that reads no file of its own in a project is refused, saying
// which shared file it reads, and so is a text past the size a rule has;
// nothing is written.
func TestProjectInstructionsExtraRefused(t *testing.T) {
	_, dir := instrProject(t)
	_, err := ProjectInstructions(dir, ProjectInstr{Extra: extraOf("codex", "Codex only.")})
	if err == nil || !strings.Contains(err.Error(), "AGENTS.md") {
		t.Errorf("codex: %v", err)
	}
	if _, err := ProjectInstructions(dir, ProjectInstr{Extra: extraOf("zed", "x")}); err == nil {
		t.Error("zed was taken")
	}
	if _, err := ProjectInstructions(dir, ProjectInstr{Extra: extraOf("claude", strings.Repeat("x", maxRuleBody+1))}); err == nil {
		t.Error("a text past the limit was taken")
	}
	gone(t, filepath.Join(dir, "AGENTS.md"))
	gone(t, filepath.Join(dir, ".claude"))
}

// A file by that name magpie didn't make is the user's: never written
// over, said so; one magpie made and the user changed (its text or its
// front matter) is the user's from then on, kept even when the agent's
// text is taken out; one deleted is written again.
func TestProjectInstructionsExtraLeavesTheUsersFiles(t *testing.T) {
	_, dir := instrProject(t)
	theirs := filepath.Join(dir, ".clinerules", "magpie.md")
	write(t, theirs, "The user's own.\n")
	res := setExtra(t, dir, "cline", "Cline only.")
	if extraProblem(res, "instructions:cline") == "" {
		t.Errorf("no problem said: %+v", res.Problems)
	}
	if got := read(t, theirs); got != "The user's own.\n" {
		t.Errorf("the user's file = %q", got)
	}
	if pv := instrOf(t, dir); len(pv.InstrExtraFiles) != 0 {
		t.Errorf("recorded: %v", pv.InstrExtraFiles)
	}
	setExtra(t, dir, "cline", "")
	if got := read(t, theirs); got != "The user's own.\n" {
		t.Errorf("the user's file after clearing = %q", got)
	}

	f := filepath.Join(dir, ".cursor", "rules", "magpie.mdc")
	setExtra(t, dir, "cursor", "One.")
	edited := "---\nalwaysApply: false\n---\n\nOne.\n"
	write(t, f, edited)
	res = setExtra(t, dir, "cursor", "Two.")
	if extraProblem(res, "instructions:cursor") == "" {
		t.Errorf("no problem said for the edited file: %+v", res.Problems)
	}
	if got := read(t, f); got != edited {
		t.Errorf("an edited file was written over: %q", got)
	}
	setExtra(t, dir, "cursor", "")
	if got := read(t, f); got != edited {
		t.Errorf("an edited file was taken away: %q", got)
	}

	k := filepath.Join(dir, ".kiro", "steering", "magpie.md")
	setExtra(t, dir, "kiro-cli", "Kiro.")
	if err := os.Remove(k); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	if got := read(t, k); got != "Kiro.\n" {
		t.Errorf("a deleted file came back as %q", got)
	}
}

// A file of magpie's that can't be read is unknown: its record stays and
// nothing is written over or taken away; once it reads again, the text
// taken out removes it.
func TestProjectInstructionsExtraUnreadableIsUnknown(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "Mine.")
	f := filepath.Join(dir, ".claude", "rules", "magpie.md")
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	// a folder where the file was: read fails, on every system
	write(t, filepath.Join(f, "x"), "")
	res := setExtra(t, dir, "claude", "")
	if extraProblem(res, "instructions:claude") == "" {
		t.Errorf("no problem said: %+v", res.Problems)
	}
	if pv := instrOf(t, dir); strings.Join(pv.InstrExtraFiles, ",") != ".claude/rules/magpie.md" {
		t.Errorf("the record went: %v", pv.InstrExtraFiles)
	}
	if fi, err := os.Stat(f); err != nil || !fi.IsDir() {
		t.Errorf("what was there was touched: %v", err)
	}
}

// A file in the project is never written through a link out of it (a
// folder on the way included), nor through one to nothing, nor where a
// folder on the way is a file (Cline's older single .clinerules).
func TestProjectInstructionsExtraStaysInTheProject(t *testing.T) {
	_, dir := instrProject(t)
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(dir, ".claude")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := os.Symlink(filepath.Join(out, "nothing"), filepath.Join(dir, ".kiro")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ".clinerules"), "Cline's single file.\n")
	res := setExtra(t, dir, "claude", "C.", "kiro-cli", "K.", "cline", "L.")
	for _, id := range []string{"claude", "kiro-cli", "cline"} {
		if extraProblem(res, "instructions:"+id) == "" {
			t.Errorf("%s: no problem said: %+v", id, res.Problems)
		}
	}
	gone(t, filepath.Join(out, "rules"))
	gone(t, filepath.Join(out, "nothing"))
	if got := read(t, filepath.Join(dir, ".clinerules")); got != "Cline's single file.\n" {
		t.Errorf(".clinerules = %q", got)
	}
	if pv := instrOf(t, dir); len(pv.InstrExtraFiles) != 0 {
		t.Errorf("recorded: %v", pv.InstrExtraFiles)
	}
}

// An agent's own file that is, links followed, the project's shared
// instructions file or another agent's own is left alone, said so: two
// agents, or the shared text and one agent's, would write over each other.
func TestProjectInstructionsExtraNoSharedFile(t *testing.T) {
	_, dir := instrProject(t)
	// .kiro/steering is Claude Code's rules folder by a link
	write(t, filepath.Join(dir, ".claude", "rules", ".keep"), "")
	if err := os.MkdirAll(filepath.Join(dir, ".kiro"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, ".claude", "rules"), filepath.Join(dir, ".kiro", "steering")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	// Cursor's rules folder holds a hard link to the project's AGENTS.md,
	// named as magpie's file would be
	setInstr(t, dir, "Shared.", "codex")
	if err := os.MkdirAll(filepath.Join(dir, ".cursor", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "AGENTS.md"), filepath.Join(dir, ".cursor", "rules", "magpie.mdc")); err != nil {
		t.Skip("no hard links here:", err)
	}
	agents := read(t, filepath.Join(dir, "AGENTS.md"))
	res := setExtra(t, dir, "claude", "C.", "kiro-cli", "K.", "cursor", "Cu.")
	for _, id := range []string{"claude", "kiro-cli"} {
		if why := extraProblem(res, "instructions:"+id); !strings.Contains(why, "another agent's own") {
			t.Errorf("%s: %q", id, why)
		}
	}
	if why := extraProblem(res, "instructions:cursor"); !strings.Contains(why, "AGENTS.md") {
		t.Errorf("cursor: %q", why)
	}
	gone(t, filepath.Join(dir, ".claude", "rules", "magpie.md"))
	if got := read(t, filepath.Join(dir, "AGENTS.md")); got != agents {
		t.Errorf("AGENTS.md = %q", got)
	}
	if pv := instrOf(t, dir); len(pv.InstrExtraFiles) != 0 {
		t.Errorf("recorded: %v", pv.InstrExtraFiles)
	}
}

// A project holding the home folder has an agent's user-wide rules folder
// inside it: a project file that is, through a link, one of the files
// magpie writes there for every project is left alone.
func TestProjectInstructionsExtraNeverAUserWideRule(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Dir(h)
	ok(t)(AddProject(dir))
	if err := os.MkdirAll(filepath.Join(h, ".claude", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h, ".claude"), filepath.Join(dir, ".claude")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	res := setExtra(t, dir, "claude", "Project.")
	if extraProblem(res, "instructions:claude") == "" {
		t.Errorf("no problem said: %+v", res.Problems)
	}
	gone(t, filepath.Join(h, ".claude", "rules", "magpie.md"))
}

// The agents' own follow the project into its other worktrees, each
// keeping its own records, and come out with it.
func TestProjectInstructionsExtraFollowWorktrees(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "Here.")
	wt := filepath.Join(filepath.Dir(dir), "app-wt")
	own := filepath.Join(dir, ".git", "worktrees", "app-wt")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
	write(t, filepath.Join(own, "commondir"), "../..\n")
	keepProjectTrees()
	f := filepath.Join(wt, ".claude", "rules", "magpie.md")
	if got := read(t, f); got != "Here.\n" {
		t.Fatalf("the worktree's file = %q", got)
	}
	// the worktree's file changed there is the worktree's; the main one's follows
	write(t, f, "The branch's.\n")
	setExtra(t, dir, "claude", "Again.")
	if got := read(t, filepath.Join(dir, ".claude", "rules", "magpie.md")); got != "Again.\n" {
		t.Errorf("the project's file = %q", got)
	}
	if got := read(t, f); got != "The branch's.\n" {
		t.Errorf("the worktree's changed file = %q", got)
	}
	setExtra(t, dir, "claude", "")
	gone(t, filepath.Join(dir, ".claude"))
	if got := read(t, f); got != "The branch's.\n" {
		t.Errorf("the worktree's changed file after clearing = %q", got)
	}

	// MainOnly takes a worktree's back out
	setExtra(t, dir, "kiro-cli", "K.")
	k := filepath.Join(wt, ".kiro", "steering", "magpie.md")
	if got := read(t, k); got != "K.\n" {
		t.Fatalf("the worktree's kiro file = %q", got)
	}
	ok(t)(ProjectMainOnly(dir, true))
	gone(t, filepath.Join(wt, ".kiro"))
	if got := read(t, filepath.Join(dir, ".kiro", "steering", "magpie.md")); got != "K.\n" {
		t.Errorf("the project's kiro file = %q", got)
	}
}

// A project removed takes its agents' own files away; removed keeping
// what magpie wrote, they stay.
func TestRemoveProjectTakesTheAgentsOwnOut(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "C.")
	ok(t)(RemoveProject(dir, false))
	gone(t, filepath.Join(dir, ".claude"))
	for _, p := range instrView(t).Projects {
		if p.Dir == dir {
			t.Errorf("still a project: %+v", p)
		}
	}
	ok(t)(AddProject(dir))
	setExtra(t, dir, "cline", "L.")
	ok(t)(RemoveProject(dir, true))
	if got := read(t, filepath.Join(dir, ".clinerules", "magpie.md")); got != "L.\n" {
		t.Errorf("kept = %q", got)
	}
}

// Projects that share a text share the text alone: each keeps its own
// agents' instructions.
func TestProjectInstructionsExtraNotShared(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{a, b} {
		gitInit(t, d)
		ok(t)(AddProject(d))
	}
	setInstr(t, a, "Shared.", "codex")
	setExtra(t, a, "claude", "A's own.")
	ok(t)(ProjectInstructions(a, ProjectInstr{With: &[]string{b}}))
	setExtra(t, b, "claude", "B's own.")
	setInstr(t, b, "Shared, changed.")
	if got := read(t, filepath.Join(a, ".claude", "rules", "magpie.md")); got != "A's own.\n" {
		t.Errorf("a's = %q", got)
	}
	if got := read(t, filepath.Join(b, ".claude", "rules", "magpie.md")); got != "B's own.\n" {
		t.Errorf("b's = %q", got)
	}
	if pa := instrOf(t, a); pa.Instr != "Shared, changed." {
		t.Errorf("a's text = %q", pa.Instr)
	}
}

// The shared part's files and their hashes are as they were with an
// agent's own set beside them: a magpie from before reads its InstrFiles
// unchanged and finds nothing of the agents' own to touch.
func TestProjectInstructionsExtraLeavesTheSharedRecords(t *testing.T) {
	_, dir := instrProject(t)
	setInstr(t, dir, "Shared.", "claude", "codex")
	before := projectRecord(t, dir)
	setExtra(t, dir, "claude", "Own.")
	after := projectRecord(t, dir)
	if before["instrFiles"] != after["instrFiles"] {
		t.Errorf("instrFiles changed:\n%s\n%s", before["instrFiles"], after["instrFiles"])
	}
	if after["instrExtraFiles"] == "" {
		t.Error("no instrExtraFiles saved")
	}
}

func projectRecord(t *testing.T, dir string) map[string]string {
	t.Helper()
	var doc struct {
		Projects []map[string]json.RawMessage `json:"projects"`
	}
	if err := json.Unmarshal([]byte(read(t, path())), &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range doc.Projects {
		var d string
		_ = json.Unmarshal(p["dir"], &d)
		if d == dir {
			for k, v := range p {
				out[k] = string(v)
			}
		}
	}
	return out
}

// An export carries each agent's own; applied, a folder takes those it has
// none of, keeps its own, names an agent this magpie gives none, and
// again changes nothing.
func TestProjectExportCarriesTheAgentsOwn(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{a, b} {
		gitInit(t, d)
		ok(t)(AddProject(d))
	}
	setExtra(t, a, "claude", "A's Claude.", "cline", "A's Cline.")
	e, err := ExportProject(a)
	if err != nil {
		t.Fatal(err)
	}
	if e.InstrExtra["claude"] != "A's Claude." || e.Instr != "" {
		t.Fatalf("export: %+v", e)
	}
	setExtra(t, b, "cline", "B's Cline.")
	e.InstrExtra["codex"] = "Not a thing."
	out, err := ApplyProject(b, e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(out.Missing, "\n"), "instructions for codex") {
		t.Errorf("missing: %v", out.Missing)
	}
	if got := read(t, filepath.Join(b, ".claude", "rules", "magpie.md")); got != "A's Claude.\n" {
		t.Errorf("b's claude = %q", got)
	}
	if got := read(t, filepath.Join(b, ".clinerules", "magpie.md")); got != "B's Cline.\n" {
		t.Errorf("b's cline = %q", got)
	}
	before := projectRecord(t, b)
	if _, err := ApplyProject(b, e); err != nil {
		t.Fatal(err)
	}
	if after := projectRecord(t, b); after["instrExtra"] != before["instrExtra"] || after["instrExtraFiles"] != before["instrExtraFiles"] {
		t.Errorf("applied again changed it:\n%v\n%v", before, after)
	}
}

// A project whose folder is gone with only an agent's own says so.
func TestProjectInstructionsExtraFolderGone(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "C.")
	moved := dir + "-moved"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range res.Problems {
		if p.Agent == dir && p.Error == "the folder is gone" {
			found = true
		}
	}
	if !found {
		t.Errorf("problems: %+v", res.Problems)
	}
}

// An agent's own file that is, through a link, the project's shared
// instructions file is never rewritten or removed either: the text taken
// out keeps it and its record, said so, and the user's CLAUDE.md linked
// to it still reads.
func TestProjectInstructionsExtraClearedKeepsALinkedFile(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "C.")
	f := filepath.Join(dir, ".claude", "rules", "magpie.md")
	if err := os.Symlink(f, filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	for _, text := range []string{"D.", ""} {
		res := setExtra(t, dir, "claude", text)
		if why := extraProblem(res, "instructions:claude"); !strings.Contains(strings.ToLower(why), "claude.md") {
			t.Errorf("%q: no problem said: %+v", text, res.Problems)
		}
		if got := read(t, f); got != "C.\n" {
			t.Errorf("%q: the file = %q", text, got)
		}
		if got := read(t, filepath.Join(dir, "CLAUDE.md")); got != "C.\n" {
			t.Errorf("%q: CLAUDE.md through the link = %q", text, got)
		}
		if pv := instrOf(t, dir); strings.Join(pv.InstrExtraFiles, ",") != ".claude/rules/magpie.md" {
			t.Errorf("%q: the record went: %v", text, pv.InstrExtraFiles)
		}
	}
}

// The shared text, synced before the agents' own, never goes into a file
// one agent's own are in: not through a link from AGENTS.md, nor by the
// name an agent's settings give (context.fileName). That file's bytes and
// its record stay as magpie wrote them, and a file with no clash is
// written as ever.
func TestProjectInstructionsSharedNeverWritesAnAgentsOwn(t *testing.T) {
	h, dir := instrProject(t)
	setExtra(t, dir, "claude", "Own.", "kiro-cli", "Kiro.")
	own := filepath.Join(dir, ".claude", "rules", "magpie.md")
	if err := os.Symlink(own, filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	write(t, filepath.Join(h, ".gemini", "settings.json"), `{"context": {"fileName": [".kiro/steering/magpie.md"]}}`)
	before := projectRecord(t, dir)["instrExtraFiles"]
	res := mayProblem(t)(ProjectInstructions(dir, ProjectInstr{Text: strRef("Shared."), Agents: &[]string{"codex", "claude", "gemini"}}))
	if why := extraProblem(res, "instructions"); !strings.Contains(why, "one agent's own") {
		t.Errorf("no problem said: %+v", res.Problems)
	}
	if got := read(t, own); got != "Own.\n" {
		t.Errorf("claude's own through AGENTS.md = %q", got)
	}
	if got := read(t, filepath.Join(dir, ".kiro", "steering", "magpie.md")); got != "Kiro.\n" {
		t.Errorf("kiro's own by gemini's file name = %q", got)
	}
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); got != block("Shared.")+"\n" {
		t.Errorf("CLAUDE.md = %q", got)
	}
	mayProblem(t)(Sync())
	if got := read(t, own); got != "Own.\n" {
		t.Errorf("claude's own after a sync = %q", got)
	}
	if after := projectRecord(t, dir)["instrExtraFiles"]; after != before {
		t.Errorf("the records changed:\n%s\n%s", before, after)
	}
	// the shared text out: AGENTS.md, never written, isn't touched either
	mayProblem(t)(ProjectInstructions(dir, ProjectInstr{Text: strRef("")}))
	if got := read(t, own); got != "Own.\n" {
		t.Errorf("claude's own after the text went = %q", got)
	}
}

// Where the file system folds case (Windows, macOS), two paths not there
// yet that differ only by case are one file; elsewhere they are two.
func TestProjectInstructionsExtraOneFileByCase(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, ".claude", "rules", "magpie.md")
	b := filepath.Join(dir, ".Claude", "RULES", "Magpie.md")
	if got := oneFile(a, b); got != foldsCase {
		t.Errorf("oneFile by case = %v, want %v (%s)", got, foldsCase, runtime.GOOS)
	}
	if oneFile(a, filepath.Join(dir, ".claude", "rules", "other.md")) {
		t.Error("two names are one file")
	}
}

// An export that gives Antigravity two different texts under its two
// names takes neither, and says so; the same text under both is one. One
// agent's text too long is named, and every other agent's is still taken.
func TestProjectExportAgentsOwnEachByItself(t *testing.T) {
	sandbox(t)
	b := filepath.Join(t.TempDir(), "b")
	gitInit(t, b)
	e := &ProjectExport{Kind: ProjectExportKind, Version: 1, InstrExtra: map[string]string{
		"agy": "A.", "antigravity": "B.", "claude": "C.", "cline": strings.Repeat("x", maxRuleBody+1),
	}}
	out, err := ApplyProject(b, e)
	if err != nil {
		t.Fatal(err)
	}
	missing := strings.Join(out.Missing, "\n")
	if !strings.Contains(missing, "instructions for antigravity") || !strings.Contains(missing, "neither is taken") {
		t.Errorf("the two texts weren't named: %v", out.Missing)
	}
	if !strings.Contains(missing, "instructions for cline") {
		t.Errorf("the long one wasn't named: %v", out.Missing)
	}
	if got := read(t, filepath.Join(b, ".claude", "rules", "magpie.md")); got != "C.\n" {
		t.Errorf("claude's = %q", got)
	}
	gone(t, filepath.Join(b, ".agents"))
	gone(t, filepath.Join(b, ".clinerules"))

	c := filepath.Join(t.TempDir(), "c")
	gitInit(t, c)
	out, err = ApplyProject(c, &ProjectExport{Kind: ProjectExportKind, Version: 1, InstrExtra: map[string]string{"agy": "Same.", "antigravity": " Same.\r\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Missing) != 0 {
		t.Errorf("missing: %v", out.Missing)
	}
	if got := read(t, filepath.Join(c, ".agents", "rules", "magpie.md")); got != "---\ntrigger: always_on\n---\n\nSame.\n" {
		t.Errorf("antigravity's = %q", got)
	}
}

// A worktree that can't be looked at (no access, a drive away) keeps its
// records, said so: once it can be again and is no longer the project's,
// magpie's file there comes out, instead of being left behind unknown.
func TestProjectInstructionsExtraUnreadableWorktreeKeepsItsRecords(t *testing.T) {
	_, dir := instrProject(t)
	setExtra(t, dir, "claude", "Here.")
	wt := filepath.Join(filepath.Dir(dir), "app-wt")
	own := filepath.Join(dir, ".git", "worktrees", "app-wt")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
	write(t, filepath.Join(own, "commondir"), "../..\n")
	keepProjectTrees()
	f := filepath.Join(wt, ".claude", "rules", "magpie.md")
	if got := read(t, f); got != "Here.\n" {
		t.Fatalf("the worktree's file = %q", got)
	}
	// no longer one of the repository's worktrees, and unreadable
	if err := os.RemoveAll(own); err != nil {
		t.Fatal(err)
	}
	was := statTree
	t.Cleanup(func() { statTree = was })
	statTree = func(p string) (os.FileInfo, error) {
		if p == wt {
			return nil, &os.PathError{Op: "stat", Path: p, Err: os.ErrPermission}
		}
		return was(p)
	}
	res := mayProblem(t)(Sync())
	said := false
	for _, pr := range res.Problems {
		if pr.Agent == wt && strings.Contains(pr.Error, "can't be read") {
			said = true
		}
	}
	if !said {
		t.Errorf("no problem said: %+v", res.Problems)
	}
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, p := range l.Projects {
		for _, tr := range p.Trees {
			kept = kept || tr.Dir == wt && len(tr.InstrExtraFiles) == 1
		}
	}
	if !kept {
		t.Errorf("the worktree's records went")
	}
	statTree = was
	ok(t)(Sync())
	gone(t, f)
}

// mayProblem is ok for a change whose guards are to say something: only
// an error fails the test.
func mayProblem(t *testing.T) func(*Result, error) *Result {
	return func(r *Result, err error) *Result {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

func strRef(s string) *string { return &s }
