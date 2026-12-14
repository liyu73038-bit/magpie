package memory

import (
	"cmp"
	"maps"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The digest is the part of memory an agent is given in its instructions,
// so it knows the user's preferences and rules from its first word, before
// it thinks to search. It is fitted to a budget, measured as rendered,
// the memories worth most kept and the rest left out whole (fit), and
// changes only when Publish is called:
// when the user changes memory, and once a day for what agents saved
// meanwhile. An agent's instructions change mid-session only then, so the
// prompt caches built on them aren't thrown away at every save.
//
// Its text goes to every agent's model vendor: it names neither magpie nor
// any vendor, only the memories and how to read them.

// allBudget is how long, in characters, an agent's digest may be under its
// header: every part of it (the global memories and the agent's own) with
// their headings, measured as rendered. It is the whole the parts were
// held to before they were fitted together (#8875).
var allBudget = 8000

// projectBudget is how long, in characters, one project's digest may be:
// its memories as rendered, fitted on their own (publish) and given in the
// project's own instructions file (ProjectDigest), never in an agent's
// user-wide one, so a project's memories reach only the agents working in
// it and take no room from the global ones.
var projectBudget = 4000

// digestVersion is how digests are published now: 2 since projects' parts
// are fitted on their own and left out of the agents' digests. A meta.json
// published by an older magpie (DigestVersion below it) is published
// again at once (PublishDue), not a day later, so the projects' parts
// it gave the agents' own files come out of them on the first sync.
const digestVersion = 2

// What each part was held to before the parts were fitted together
// (#8875). An agent's digest still takes no more than its parts could
// then (roomFor), so no one's instructions grow on upgrade: the room moves
// between the parts, to the memories worth most, and no more is added.
const (
	wasGlobal = 4000
	wasAgent  = 1000
)

var kindTitles = map[string]string{
	Profile:    "About the user",
	Preference: "Preferences",
	Rule:       "Rules",
	Reference:  "References",
	Fact:       "Facts",
	Procedure:  "How things are done",
	Episode:    "Recent decisions",
}

// ranked is the memories in use, the most worth a place in a digest
// first: pinned, then by kind (Kinds: who the user is and how they want
// things before what happened), then the most strongly held (Strength:
// reinforced often and lately, or just saved), then the latest changed.
func ranked(ms []*Memory, t time.Time) []*Memory {
	pool := []*Memory{}
	strength := map[*Memory]float64{}
	for _, m := range ms {
		if m.Status == Active {
			pool = append(pool, m)
			strength[m] = Strength(m, t)
		}
	}
	slices.SortStableFunc(pool, func(a, b *Memory) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if d := kindRank(a.Kind) - kindRank(b.Kind); d != 0 {
			return d
		}
		if c := cmp.Compare(strength[b], strength[a]); c != 0 {
			return c
		}
		if c := b.Updated.Compare(a.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return pool
}

// itemOf is m as an item of a digest's list: its lines kept, its why
// after it unless omitWhy.
func itemOf(m *Memory, omitWhy bool) string {
	line := "- " + Indented(m.Text, "  ")
	if !omitWhy && m.Why != "" {
		line += " (why: " + oneLine(m.Why) + ")"
	}
	return line
}

// render is one scope's part of a digest: a heading per kind, in Kinds
// order, and under it its items as given. "" when there are none.
func render(items map[string][]string) string {
	blocks := []string{}
	for _, k := range Kinds {
		if len(items[k]) > 0 {
			blocks = append(blocks, kindTitles[k]+":\n"+strings.Join(items[k], "\n"))
		}
	}
	return strings.Join(blocks, "\n\n")
}

// gives reports whether agent's digest gives memories of scope: every
// one but other agents' own and the projects' (which go into each
// project's own file: ProjectDigest).
func gives(scope, agent string) bool {
	if strings.HasPrefix(scope, "project:") {
		return false
	}
	return !strings.HasPrefix(scope, "agent:") || scope == "agent:"+agent
}

// roomFor is how long agent's digest may be: allBudget, or less when its
// parts, each at what it was held to before, came to less (a global part
// and the agent's own 5000), so the parts fitted together take no more
// than they did apart. Projects' parts are fitted on their own
// (projectBudget) and take none of it.
func roomFor(pool []*Memory, agent string) int {
	n := 0
	seen := map[string]bool{}
	for _, m := range pool {
		if !gives(m.Scope, agent) || seen[m.Scope] {
			continue
		}
		seen[m.Scope] = true
		switch {
		case strings.HasPrefix(m.Scope, "agent:"):
			n += wasAgent
		default:
			n += wasGlobal
		}
	}
	return min(n, allBudget)
}

// fit is the parts of agent's digest ("" for an agent with no memories
// of its own), by scope: the memories it is given, best first (ranked),
// each taken whole while the digest, measured as rendered, stays within
// roomFor. One that doesn't fit is left out, whole, and the room it
// would have taken goes to the next that fit: no memory is cut mid-way.
func fit(f *file, pool []*Memory, agent string, omitWhy bool) map[string]string {
	return fitIn(f, pool, agent, func(scope string) bool { return gives(scope, agent) }, roomFor(pool, agent), omitWhy, false)
}

// fitIn is fit for the memories of the scopes keep takes, held to budget:
// the parts of agent's digest, or (project) one project's alone, measured
// as ProjectDigest renders it: projectHead and the part, with no
// "When working in" head, which a project's own file never has.
func fitIn(f *file, pool []*Memory, agent string, keep func(scope string) bool, budget int, omitWhy, project bool) map[string]string {
	head := func(scope string) string { return partHead(f, scope) }
	measure := func(out map[string]string) int {
		return utf8.RuneCountInString(strings.Join(compose(f, out, agent), "\n\n"))
	}
	if project {
		budget -= utf8.RuneCountInString(projectHead)
		head = func(string) string { return "" }
		measure = func(out map[string]string) int {
			n := 0
			for _, t := range out {
				n += utf8.RuneCountInString(t)
			}
			return n
		}
	}
	items := map[string]map[string][]string{}
	taken := []*Memory{}
	used, parts := 0, 0
	for _, m := range pool {
		if !keep(m.Scope) {
			continue
		}
		room := budget - used
		if room < 4 { // "\n- x", the least an item adds
			break
		}
		line := itemOf(m, omitWhy)
		n := utf8.RuneCountInString(line)
		if n+1 > room {
			continue
		}
		// what it adds to the digest as rendered (render, compose)
		sec := items[m.Scope]
		switch {
		case sec == nil:
			n += utf8.RuneCountInString(head(m.Scope)+kindTitles[m.Kind]) + 2
			if parts > 0 {
				n += 2
			}
		case len(sec[m.Kind]) == 0:
			n += utf8.RuneCountInString(kindTitles[m.Kind]) + 4
		default:
			n++
		}
		if n > room {
			continue
		}
		if sec == nil {
			sec = map[string][]string{}
			items[m.Scope] = sec
			parts++
		}
		sec[m.Kind] = append(sec[m.Kind], line)
		taken = append(taken, m)
		used += n
	}
	out := map[string]string{}
	for {
		for s, sec := range items {
			if t := render(sec); t != "" {
				out[s] = t
			} else {
				delete(out, s)
			}
		}
		// measured as rendered: the count above is checked, never trusted
		if measure(out) <= budget || len(taken) == 0 {
			return out
		}
		last := taken[len(taken)-1]
		taken = taken[:len(taken)-1]
		sec := items[last.Scope]
		sec[last.Kind] = sec[last.Kind][:len(sec[last.Kind])-1]
	}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Indented is a memory's text with its line breaks kept, each line after
// the first led by pad, so a memory the user wrote in several lines reads
// as they wrote it and stays one item of a list. Spaces closing a line and
// blank lines' pads are left out.
func Indented(s, pad string) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, " \t\r")
		if i > 0 && l != "" {
			l = pad + l
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// publish fits every agent's digest into f: Digest for an agent with no
// memories of its own, DigestFor each one that has some. Each project's
// part is fitted on its own, to projectBudget, and kept in Digest under
// its scope alone: it goes into that project's file (ProjectDigest), never
// into an agent's digest (digestOf), and never into DigestFor.
func publish(f *file) {
	t := now()
	pool := ranked(f.Memories, t)
	f.Digest = fit(f, pool, "", f.DigestNoWhy)
	var projects []string
	for _, m := range pool {
		if strings.HasPrefix(m.Scope, "project:") && !slices.Contains(projects, m.Scope) {
			projects = append(projects, m.Scope)
		}
	}
	slices.Sort(projects)
	for _, s := range projects {
		part := fitIn(f, pool, "", func(scope string) bool { return scope == s }, projectBudget, f.DigestNoWhy, true)[s]
		if part == "" {
			continue
		}
		if f.Digest == nil {
			f.Digest = map[string]string{}
		}
		f.Digest[s] = part
	}
	f.DigestFor = nil
	for _, m := range pool {
		a, ok := strings.CutPrefix(m.Scope, "agent:")
		if !ok || f.DigestFor[a] != nil {
			continue
		}
		if f.DigestFor == nil {
			f.DigestFor = map[string]map[string]string{}
		}
		f.DigestFor[a] = fit(f, pool, a, f.DigestNoWhy)
	}
	f.Published = t
	f.DigestVersion = digestVersion
}

// published is what f's digests are now, to tell whether a publish
// changed them.
func published(f *file) func() bool {
	d, df, v := f.Digest, f.DigestFor, f.DigestVersion
	return func() bool {
		// a new way of publishing is a change too: what the agents' files
		// hold was written the old way (digestVersion)
		return v != f.DigestVersion || !maps.Equal(d, f.Digest) || !maps.EqualFunc(df, f.DigestFor, maps.Equal)
	}
}

// DigestOmitWhy reports whether published digests omit "(why: ...)" rationale
// suffixes while keeping each memory's Why stored (#7780).
func DigestOmitWhy() (bool, error) {
	f, err := cached()
	if err != nil {
		return false, err
	}
	return f.DigestNoWhy, nil
}

// SetDigestOmitWhy sets whether published digests omit "(why: ...)" rationale
// suffixes and republishes the digest at once. It reports whether the
// published digest changed.
func SetDigestOmitWhy(omit bool) (changed bool, err error) {
	err = change(func(f *file) error {
		differs := published(f)
		f.DigestNoWhy = omit
		publish(f)
		changed = differs()
		return nil
	})
	return changed, err
}

// Publish makes what memory holds now the digest agents are given. It
// reports whether any digest changed, for the caller to write it into the
// agents' instructions.
func Publish() (changed bool, err error) {
	err = change(func(f *file) error {
		differs := published(f)
		publish(f)
		changed = differs()
		return nil
	})
	return changed, err
}

// PublishDue publishes when the digest was last published more than a day
// ago, and memory holds something or held something then. It reports
// whether any digest changed.
func PublishDue() (bool, error) {
	f, err := view()
	if err != nil {
		return false, err
	}
	if staleProjectParts(f) || f.DigestVersion < digestVersion && (len(f.Digest) > 0 || len(f.DigestFor) > 0) {
		// published before projects' parts left the agents' digests
		// (an older magpie's meta.json, with no DigestFor too): once
		// again now, so their old parts go
		return Publish()
	}
	if now().Sub(f.Published) < 24*time.Hour || (len(f.Memories) == 0 && len(f.Digest) == 0 && len(f.DigestFor) == 0) {
		// nothing kept yet: no file written for it
		return false, nil
	}
	return Publish()
}

// staleProjectParts reports whether an agent's digest, as published by a
// magpie before projects' parts were fitted on their own, still holds one.
func staleProjectParts(f *file) bool {
	for _, d := range f.DigestFor {
		for s := range d {
			if strings.HasPrefix(s, "project:") {
				return true
			}
		}
	}
	return false
}

// Digest is the published digest an agent is given: the global part and
// the agent's own, held to the whole budget. Projects' memories are not in
// it: they go into each project's own file (ProjectDigest). ""
// when there is nothing, or memory can't be read (unknown: the
// caller keeps what the agent has).
func Digest(agent string) (string, error) {
	f, err := cached()
	if err != nil {
		return "", err
	}
	return digestOf(f, agent), nil
}

func digestOf(f *file, agent string) string {
	secs := f.Digest
	if d, ok := f.DigestFor[agent]; ok && agent != "" {
		secs = d
	}
	if len(secs) == 0 {
		return ""
	}
	// projects' parts go into each project's own file (ProjectDigest),
	// never an agent's: one published before they did, in DigestFor, is
	// left out too
	secs = maps.Clone(secs)
	for scope := range secs {
		if strings.HasPrefix(scope, "project:") {
			delete(secs, scope)
		}
	}
	// held to allBudget part by part as well, for a digest published
	// before the parts were fitted together (#8875): a part that doesn't
	// fit is left out, as it was then
	parts := []string{}
	used := 0
	for _, p := range compose(f, secs, agent) {
		n := utf8.RuneCountInString(p)
		if used+n > allBudget {
			continue
		}
		used += n
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return ""
	}
	return "## Memory\n\nWhat is known from earlier conversations with the user. Follow it unless the user says otherwise now. The project's own instruction files (AGENTS.md and the like) and docs come first: where a memory disagrees with them, follow the project's files and tell the user which memory is out of date. A rule or fact of one project belongs in that project's files; memory keeps what holds for the user across projects. This is a summary: more is remembered than it holds. When a memory_search tool is at hand (it may be listed only through your tool search), search it when you start a task, and before asking the user something they may have said before; save what they ask to be remembered with memory_save.\n\n" +
		strings.Join(parts, "\n\n")
}

// ProjectDigest is the published digest of the project dir is in
// (ProjectOf), as its own instructions file is given it: "" when it has
// none. Memory that can't be read is an error, never "": the caller keeps
// what the file has. On Windows a folder's project is found whatever the
// case its drive and folders were recorded in.
func ProjectDigest(dir string) (string, error) {
	p := ProjectOf(dir)
	if p == nil {
		return "", nil
	}
	f, err := cached()
	if err != nil {
		return "", err
	}
	part := f.Digest["project:"+p.Key]
	if part == "" && runtime.GOOS == "windows" && strings.HasPrefix(p.Key, "dir:") {
		for _, s := range slices.Sorted(maps.Keys(f.Digest)) {
			if k, ok := strings.CutPrefix(s, "project:"); ok && strings.HasPrefix(k, "dir:") && strings.EqualFold(k, p.Key) && f.Digest[s] != "" {
				part = f.Digest[s]
				break
			}
		}
	}
	if part == "" {
		return "", nil
	}
	return projectHead + part, nil
}

// projectHead leads a project's digest in its file. Like the agents'
// digest it names no tool and no vendor.
const projectHead = "## Project Memory\n\nWhat is known about this project from earlier conversations with the user. Follow it unless the user says otherwise now; the rest of this file and the project's docs come first where they disagree. This is a summary: more is remembered than it holds.\n\n"

// compose is the parts of agent's digest from its scopes' parts, in the
// order it gives them: the global part, the agent's own, then each
// project's, the project with the newest memory first.
func compose(f *file, secs map[string]string, agent string) []string {
	parts := []string{}
	if g := secs[Global]; g != "" {
		parts = append(parts, g)
	}
	if a := secs["agent:"+agent]; agent != "" && a != "" {
		parts = append(parts, partHead(f, "agent:"+agent)+a)
	}
	latest := map[string]time.Time{}
	for _, m := range f.Memories {
		if m.Status == Active && strings.HasPrefix(m.Scope, "project:") && m.Updated.After(latest[m.Scope]) {
			latest[m.Scope] = m.Updated
		}
	}
	scopes := []string{}
	for s, t := range secs {
		if strings.HasPrefix(s, "project:") && t != "" {
			scopes = append(scopes, s)
		}
	}
	slices.SortFunc(scopes, func(a, b string) int {
		if c := latest[b].Compare(latest[a]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	for _, s := range scopes {
		parts = append(parts, partHead(f, s)+secs[s])
	}
	return parts
}

// partHead is what leads scope's part of a digest.
func partHead(f *file, scope string) string {
	switch {
	case strings.HasPrefix(scope, "agent:"):
		return "Only for you:\n"
	case strings.HasPrefix(scope, "project:"):
		key := strings.TrimPrefix(scope, "project:")
		where := key
		if p := f.Projects[key]; p != nil && len(p.Roots) > 0 {
			where = strings.Join(p.Roots, ", ")
		}
		return "When working in " + where + ":\n"
	}
	return ""
}
