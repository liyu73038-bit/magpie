package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/proc"
)

// A project's memories (memory scope project:…) go into the project's own
// instructions file, after the project's text, in the part magpie keeps
// there (syncProjectInstr): an agent working in the project reads them,
// and no agent's user-wide file carries them (memory.Digest leaves them
// out). They go to the agents the project's instructions are for, and
// with memory switched off for the instructions (NoMemory) to none.
//
// A file git tracks in a repository that has a remote is given the
// project's text alone: the memories are the user's own notes, and such a
// file is most likely pushed for others to read. A repository with no
// remote, or a file git doesn't track, is given both.

// projectMemory is memory's published digest for the project at p.Dir,
// "" when it has none, when memory is off for the instructions, or when
// the project's instructions are for no agent. An error is memory that
// can't be read: unknown, not empty.
func (l *Library) projectMemory(p *Project) (string, error) {
	if l.Instructions.NoMemory || len(p.InstrAgents) == 0 {
		return "", nil
	}
	dir := p.Dir
	if p.memDir != "" {
		dir = p.memDir // a worktree's: the project's memories
	}
	d, err := memory.ProjectDigest(dir)
	if err != nil {
		return "", err
	}
	return markersOut(strings.TrimSpace(d)), nil
}

// projectInstrText is what magpie's part of a project file holds: the
// project's text, then its memories (mem) unless the file is kept from
// them (withMemory false). p.Instr itself is never changed.
func projectInstrText(p *Project, mem string, withMemory bool) string {
	text := markersOut(strings.TrimSpace(strings.ReplaceAll(p.Instr, "\r\n", "\n")))
	if !withMemory || mem == "" {
		return text
	}
	if text == "" {
		return mem
	}
	return text + "\n\n" + mem
}

// pushedFile reports whether abs is a file git tracks in a repository
// that has a remote: one the project's memories are kept out of. Asked of
// abs and, links followed, of the file it is: a link in the project to a
// tracked docs/rules.md is that file, pushed. An error is a question git
// can't answer (whether there is a remote): the memories stay out, and
// the caller says why.
func pushedFile(abs string) (bool, error) {
	paths := []string{abs}
	if r, err := edit.Target(abs); err == nil && filepath.Clean(r) != filepath.Clean(abs) {
		paths = append(paths, r)
	}
	for _, f := range paths {
		g, ok := gitOf(filepath.Dir(f))
		if !ok {
			continue
		}
		remote, err := gitRemotes(g.Top)
		if err != nil {
			return true, err
		}
		if remote && gitTracks(g.Top, f) {
			return true, nil
		}
	}
	return false, nil
}

// gitRemotes asks git whether the repository at top has a remote
// (git remote, so include.path, includeIf and a worktree's own config are
// git's to read); a variable for tests. Nothing printed, and git's exit 0,
// is none; a name is one; git failing or not answering is an error, never
// "none".
var gitRemotes = func(top string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := proc.CommandContext(ctx, "git", "-C", top, "remote").Output()
	if err != nil {
		return false, fmt.Errorf("git can't say whether %s has a remote: %w", top, err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

// gitTracks asks git whether it tracks abs in the worktree at top; a
// variable for tests. git's "no" (ls-files --error-unmatch's exit 1) is
// no; anything else it can't answer is yes.
var gitTracks = func(top, abs string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := proc.CommandContext(ctx, "git", "-C", top, "ls-files", "--error-unmatch", "--", abs).Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	return true
}

// syncProjectsMemory writes each project's instructions, its memories in
// them, into its files and its worktrees' again, and nothing else of the
// project: what changes when memory is published, or switched on or off
// for the instructions. A folder that can't be reached while magpie's
// part is in its files is said so: its memories there are neither
// updated nor taken out. Only a worktree that follows the project now
// (treeDirs, never with MainOnly) is given them; one kept from it
// (MainOnly) but still the repository's has magpie's part taken out, and
// a folder no longer a worktree of the repository is left as it is, said
// so, for syncTrees to take back.
func (l *Library) syncProjectsMemory(res *Result) {
	unreached := func(dir string, err error) {
		why := "not a folder"
		if err != nil {
			why = err.Error()
		}
		res.Problems = append(res.Problems, Problem{Agent: dir, What: "project:memory", Error: "the folder can't be reached (" + why + "): the project's memories in its files could not be updated or taken out"})
	}
	for _, p := range l.Projects {
		if len(p.InstrAgents) == 0 && len(p.InstrFiles) == 0 && !treesHoldInstr(p) {
			continue
		}
		if fi, err := os.Stat(p.Dir); err != nil || !fi.IsDir() {
			if len(p.InstrFiles) > 0 || treesHoldInstr(p) {
				unreached(p.Dir, err)
			}
			continue
		}
		fail := func(what string, err error) {
			res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:" + what, Error: err.Error()})
		}
		l.syncProjectInstr(p, fail)
		live := map[string]bool{}
		if !p.MainOnly {
			for _, d := range p.treeDirs() {
				live[filepath.Clean(d)] = true
			}
		}
		for _, t := range p.Trees {
			fi, err := os.Stat(t.Dir)
			if err != nil || !fi.IsDir() {
				if len(t.InstrFiles) > 0 {
					unreached(t.Dir, err)
				}
				continue
			}
			tfail := func(what string, err error) {
				res.Problems = append(res.Problems, Problem{Agent: t.Dir, What: "project:" + what, Error: err.Error()})
			}
			switch {
			case live[filepath.Clean(t.Dir)] && oneRepository(p.Dir, t.Dir):
				// still listed as a worktree, and still the repository's:
				// a folder another repository took over (its old
				// worktree's record left in .git/worktrees) is never
				// given the project's memories
				t.Instr, t.InstrAgents, t.memDir = p.Instr, p.InstrAgents, p.Dir
			case len(t.InstrFiles) == 0:
				continue
			case p.MainOnly && oneRepository(p.Dir, t.Dir):
				// kept to the project's own checkout: magpie's part out,
				// as it is edited nowhere (syncProjectInstr)
				t.Instr, t.InstrAgents, t.memDir = "", nil, p.Dir
			default:
				tfail("memory", errors.New("no longer a worktree of the project's repository: its files are left as they are, none of the project's memories written there"))
				continue
			}
			l.syncProjectInstr(t, tfail)
		}
		if err := p.keepOutOfGit(); err != nil {
			res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:", Error: "keeping it out of git: " + err.Error()})
		}
	}
}

// oneRepository reports whether the folders a and b are in one repository:
// their worktrees share the .git folder (gitWhere.Common).
func oneRepository(a, b string) bool {
	ga, ok := gitOf(a)
	if !ok {
		return false
	}
	gb, ok := gitOf(b)
	return ok && realDir(ga.Common) == realDir(gb.Common)
}

// treesHoldInstr reports whether one of p's worktrees has a file magpie
// wrote the project's instructions in.
func treesHoldInstr(p *Project) bool {
	for _, t := range p.Trees {
		if len(t.InstrFiles) > 0 {
			return true
		}
	}
	return false
}

// keptFromMemory is the problem said of a file kept from the project's
// memories: tracked by git in a repository with a remote, or a question
// git couldn't answer (err).
func keptFromMemory(rel string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %v, so the project's memories are left out of it till it can", rel, err)
	}
	return fmt.Errorf("%s is tracked by git in a repository with a remote: the project's memories are left out of it, so they aren't pushed with it", rel)
}
