package library

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// A project can give one agent instructions of its own besides the ones
// every picked agent reads (#9665): a file of magpie's that agent reads in
// a project by itself, the whole file magpie's. Only an agent whose docs
// name such a file or folder is listed; the rest read a project's
// instructions from its shared file alone (AGENTS.md, CLAUDE.md…), and a
// part for one of them would reach every agent reading that file:
//
//	Claude Code   .claude/rules/magpie.md                         every .md there, one without paths at launch (code.claude.com/docs/en/memory)
//	Antigravity   .agents/rules/magpie.md                         trigger: always_on in its front matter, which every rule there needs
//	              (antigravity.google/docs/rules; the CLI and 2.0 read one folder)
//	Kiro CLI      .kiro/steering/magpie.md                        always included without front matter (kiro.dev/docs/steering)
//	Cursor        .cursor/rules/magpie.mdc                        alwaysApply: true, or it is applied only when asked for (cursorFront)
//	Cline         .clinerules/magpie.md                           always active without front matter (docs.cline.bot/customization/cline-rules)
//	Copilot CLI   .github/instructions/magpie.instructions.md     applyTo: "**" in its front matter (docs.github.com/en/copilot)
//	CodeBuddy     .codebuddy/rules/magpie/RULE.mdc                alwaysApply: true in its front matter (CodeBuddy Code project rules)
//
// Codex (no isolated rule folder; AGENTS.override.md overrides AGENTS.md and
// .codex/config.toml developer_instructions needs trust/merge semantics),
// OpenCode (requires mutating opencode.json/opencode.jsonc instructions array
// alongside project_mcp.go), Pi (.pi/APPEND_SYSTEM.md shadows user-wide
// ~/.pi/agent/APPEND_SYSTEM.md), Gemini CLI (reads GEMINI.md alone), Qwen
// Code (reads QWEN.md alone) and the rest are not listed. A file is recorded
// with the hash of all of it as written (InstrExtraFiles), as a project's
// subagents are: magpie rewrites or removes one only while it is exactly so,
// never writes over a file there it didn't make, and one the user changed is
// theirs from then on.
var projectExtraSpecs = map[string]projectExtraSpec{
	"claude":      {rel: ".claude/rules/magpie.md"},
	"antigravity": {rel: ".agents/rules/magpie.md", front: [][2]string{{"trigger", "always_on"}}},
	"kiro-cli":    {rel: ".kiro/steering/magpie.md"},
	"cursor":      {rel: ".cursor/rules/magpie.mdc", front: [][2]string{{"alwaysApply", "true"}}},
	"cline":       {rel: ".clinerules/magpie.md"},
	"copilot":     {rel: ".github/instructions/magpie.instructions.md", front: [][2]string{{"applyTo", `"**"`}}},
	"codebuddy":   {rel: ".codebuddy/rules/magpie/RULE.mdc", front: [][2]string{{"alwaysApply", "true"}}},
}

// projectExtraSpec is an agent's own file in a project, and the front
// matter it needs to read the file in every conversation (nil: none).
type projectExtraSpec struct {
	rel   string
	front [][2]string
}

func (sp projectExtraSpec) render(body string) []byte {
	if sp.front != nil {
		return frontmatter(sp.front, body)
	}
	return plainRule(body)
}

// projectExtraKey is the key an agent's own project instructions are kept
// under: the Antigravity CLI's and Antigravity 2.0's are one, as their file is.
func projectExtraKey(id string) string {
	if id == "agy" {
		return "antigravity"
	}
	return id
}

// ProjectExtraFile is the file, in a project, magpie writes an agent's own
// instructions there into: "" for one that reads no file of its own there.
func ProjectExtraFile(agentID string) string { return projectExtraSpecs[projectExtraKey(agentID)].rel }

// ProjectExtraAgents are the keys an agent's own project instructions can
// be kept under, sorted.
func ProjectExtraAgents() []string { return slices.Sorted(maps.Keys(projectExtraSpecs)) }

// cleanExtra is an agent's own text as kept.
func cleanExtra(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }

// extraChange is a change to the agents' own project instructions by key,
// each "" for taking one out; an agent given by both its names takes one
// text, and two different ones are refused rather than one picked by the
// order a map gives.
func extraChange(in map[string]*string) (map[string]string, error) {
	out := map[string]string{}
	from := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(in)) {
		x := in[id]
		if x == nil {
			continue
		}
		k := projectExtraKey(id)
		if _, ok := projectExtraSpecs[k]; !ok {
			if f := ProjectInstrFile(id); f != "" {
				return nil, fmt.Errorf("%s reads a project's instructions from its %s alone, which other agents read too: magpie can't give it instructions of its own there", id, f)
			}
			return nil, fmt.Errorf("magpie knows of no file %s reads a project's instructions from", id)
		}
		text := cleanExtra(*x)
		if len(text) > maxRuleBody {
			return nil, fmt.Errorf("an agent's own instructions are at most %d bytes", maxRuleBody)
		}
		if was, ok := out[k]; ok && was != text {
			return nil, fmt.Errorf("%s and %s read one file in a project: give them one text", from[k], id)
		}
		out[k], from[k] = text, id
	}
	return out, nil
}

// extraKeysIn keeps a project's own instructions under the agents' keys: a
// library that kept one under agy reads it as Antigravity's.
func (p *Project) extraKeysIn() {
	if v, ok := p.InstrExtra["agy"]; ok {
		delete(p.InstrExtra, "agy")
		if p.InstrExtra["antigravity"] == "" {
			p.InstrExtra["antigravity"] = v
		}
	}
	for _, t := range p.Trees {
		t.extraKeysIn()
	}
}

// globalRuleFiles are, links followed, the files in the agents' user-wide
// folders of rules magpie writes or could: each library rule's in each
// agent's folder, and one called magpie. A project at or above the home
// folder could otherwise have an agent's own project file be one of them.
func (l *Library) globalRuleFiles() map[string]bool {
	out := map[string]bool{}
	for _, a := range l.Applied {
		for _, f := range a.Rules {
			out[realBelow(f.Path)] = true
		}
	}
	for _, t := range everyTarget() {
		sp, _ := ruleSpecOf(t)
		if sp == nil {
			continue
		}
		out[realBelow(sp.path("magpie"))] = true
		for _, r := range l.Rules {
			out[realBelow(sp.path(r.Name))] = true
		}
	}
	return out
}

// foldsCase: Windows' and macOS's file systems take a name in any case as
// the same one, so two paths not there yet that differ only by case are
// one file there once either is written.
var foldsCase = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// oneFile is whether a and b are, links followed, one file: one path (in
// any case where the file system folds it), or one file on disk by another
// name (a hard link).
func oneFile(a, b string) bool {
	if ra, rb := realBelow(a), realBelow(b); ra == rb || foldsCase && strings.EqualFold(ra, rb) {
		return true
	}
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// notFolder is the first folder on the way from the project to abs that
// is a file instead ("" for none): Cline's older single .clinerules file
// is the user's, and nothing is put where it is.
func (p *Project) notFolder(abs string) string {
	var ups []string
	for d := filepath.Dir(abs); d != p.Dir && strings.HasPrefix(d, p.Dir+string(filepath.Separator)); d = filepath.Dir(d) {
		ups = append(ups, d)
	}
	for _, d := range slices.Backward(ups) {
		fi, err := os.Stat(d)
		if err != nil {
			return ""
		}
		if !fi.IsDir() {
			return p.rel(d)
		}
	}
	return ""
}

// extraClash is why rel can't be an agent's own project file, "" when it
// can: links followed, it is an agent's user-wide instructions or rule
// file, the project's shared instructions file (by any name an agent
// reads it under, its settings' context.fileName included), or another
// agent's own. Asked before the file is written, rewritten or removed.
func (l *Library) extraClash(p *Project, rel string, globals map[string]bool) string {
	abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
	for g := range globals {
		if oneFile(abs, g) {
			return fmt.Sprintf("%s is, through a link, a file magpie writes for every project (%s): it's left as it is", rel, g)
		}
	}
	// the files magpie wrote the text in first, by the name it wrote
	var shared []string
	for _, f := range p.InstrFiles {
		shared = append(shared, f.Path)
	}
	names := map[string]bool{}
	for _, ns := range projectInstrNames {
		for _, n := range ns {
			names[n] = true
		}
	}
	for _, n := range projectInstrRenames(p.InstrAgents) {
		names[filepath.ToSlash(n)] = true
	}
	for _, n := range slices.Sorted(maps.Keys(names)) {
		if !slices.Contains(shared, n) {
			shared = append(shared, n)
		}
	}
	for _, n := range shared {
		if oneFile(abs, filepath.Join(p.Dir, filepath.FromSlash(n))) {
			return fmt.Sprintf("%s is, through a link, the project's %s, which every agent picked reads: it's left as it is", rel, n)
		}
	}
	for _, k := range ProjectExtraAgents() {
		o := projectExtraSpecs[k].rel
		if o != rel && oneFile(abs, filepath.Join(p.Dir, filepath.FromSlash(o))) {
			return fmt.Sprintf("%s is, through a link, %s, another agent's own file: it's left as it is", rel, o)
		}
	}
	return ""
}

// extraFiles are the files in p an agent's own instructions are in, or
// are to be: those recorded and those of the agents given some.
func (p *Project) extraFiles() []string {
	var out []string
	for _, f := range p.InstrExtraFiles {
		out = append(out, f.Path)
	}
	for k, text := range p.InstrExtra {
		if sp, ok := projectExtraSpecs[k]; ok && cleanExtra(text) != "" && !slices.Contains(out, sp.rel) {
			out = append(out, sp.rel)
		}
	}
	slices.Sort(out)
	return out
}

// sharedClash is why the shared instructions can't go in abs, "" when
// they can: links followed, it is a file an agent's own are in or are to
// be (syncProjectInstr runs first, and would write that file over).
func (p *Project) sharedClash(abs string, extra []string) string {
	for _, rel := range extra {
		if oneFile(abs, filepath.Join(p.Dir, filepath.FromSlash(rel))) {
			return fmt.Sprintf("%s is, through a link or by its name, %s, the file of one agent's own instructions: it's left as it is", p.rel(abs), rel)
		}
	}
	return ""
}

// syncProjectInstrExtra writes each agent's own project instructions into
// its file in the project, and takes away a file of magpie's no longer
// wanted. A file is written only where there is none, rewritten or removed
// only while it is as magpie wrote it, and left as it is otherwise, said so
// (fail). None of the three is done to a file that is, links followed,
// another one magpie writes (extraClash), and only a file magpie made, by
// the name its agent reads, is ever removed. What is unknown (a file that
// can't be read) keeps its record.
func (l *Library) syncProjectInstrExtra(p *Project, fail func(what string, err error)) {
	if len(p.InstrExtra) == 0 && len(p.InstrExtraFiles) == 0 {
		return
	}
	want := map[string][]byte{} // file → what goes in it
	whose := map[string]string{}
	for k, text := range p.InstrExtra {
		sp, ok := projectExtraSpecs[k]
		if text = cleanExtra(text); !ok || text == "" {
			continue
		}
		want[sp.rel], whose[sp.rel] = sp.render(text), k
	}
	rec := map[string]InstrFile{}
	for _, f := range p.InstrExtraFiles {
		rec[f.Path] = f
		for k, sp := range projectExtraSpecs {
			if sp.rel == f.Path {
				whose[f.Path] = k
			}
		}
	}
	var globals map[string]bool // found once, for the first file
	var kept []InstrFile
	rels := slices.Sorted(maps.Keys(rec))
	for rel := range want {
		if _, ok := rec[rel]; !ok {
			rels = append(rels, rel)
		}
	}
	slices.Sort(rels)
	for _, rel := range rels {
		r, had := rec[rel]
		body, wanted := want[rel]
		what := "instructions"
		if whose[rel] != "" {
			what += ":" + whose[rel]
		}
		keep := func(err error) {
			fail(what, err)
			if had {
				kept = append(kept, r)
			}
		}
		abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
		if err := p.inside(abs); err != nil {
			keep(err)
			continue
		}
		if d := p.notFolder(abs); d != "" {
			keep(fmt.Errorf("%s in the project is a file, not a folder: it's left as it is", d))
			continue
		}
		if had && !wanted && (whose[rel] == "" || !r.Made) {
			// a record by no agent's file name, or of a file magpie didn't
			// make: nothing of magpie's to take away, the file left as it is
			fail(what, fmt.Errorf("%s isn't a file magpie made for an agent's own instructions: it's left as it is", rel))
			continue
		}
		if globals == nil {
			globals = l.globalInstrFiles()
			maps.Copy(globals, l.globalRuleFiles())
		}
		if why := l.extraClash(p, rel, globals); why != "" {
			keep(errors.New(why))
			continue
		}
		cur, err := os.ReadFile(abs)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if !wanted {
				continue // gone already
			}
		case err != nil:
			keep(err)
			continue
		case !had:
			fail(what, fmt.Errorf("%s is in the project already and isn't magpie's: it's left as it is", rel))
			continue
		case hash(string(cur)) != r.Hash:
			// changed in the project: the user's from now on, even with
			// the agent's text taken out
			fail(what, fmt.Errorf("%s was changed in the project: it's left as it is, the user's now", rel))
			continue
		case !wanted:
			if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
				keep(err)
			}
			continue
		case bytes.Equal(cur, body):
			kept = append(kept, InstrFile{Path: rel, Hash: hash(string(body)), Made: true})
			continue
		}
		if cur == nil {
			if err := p.mkdirs(filepath.Dir(abs)); err != nil {
				keep(err)
				continue
			}
		}
		if err := edit.WriteAtomic(abs, body); err != nil {
			keep(err)
			continue
		}
		kept = append(kept, InstrFile{Path: rel, Hash: hash(string(body)), Made: true})
	}
	slices.SortFunc(kept, func(x, y InstrFile) int { return strings.Compare(x.Path, y.Path) })
	p.InstrExtraFiles = kept
}
