package memory

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// saveProject saves text as a memory of the project dir is in.
func saveProject(t *testing.T, dir, text string, why ...string) *Memory {
	t.Helper()
	p := ProjectOf(dir)
	in := Input{Text: str(text), Kind: str(Rule), Scope: str(ScopeOf(p))}
	if len(why) > 0 {
		in.Why = str(why[0])
	}
	m, _, err := Save(in, FromAgent, &Source{Agent: "codex"}, p)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A project's memories are in no agent's digest, however much room the
// global part leaves: they go into the project's own file.
func TestGlobalDigestHasNoProjectPart(t *testing.T) {
	fresh(t)
	dir := t.TempDir()
	save(t, "Answer in Chinese", Preference, Global)
	save(t, "Keep codex commits small", Rule, "agent:codex")
	saveProject(t, dir, "Deploy this project with make ship")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"", "codex", "claude"} {
		d, err := Digest(agent)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(d, "make ship") || strings.Contains(d, "When working in") || strings.Contains(d, dir) {
			t.Fatalf("agent %q's digest has the project's memory:\n%s", agent, d)
		}
		if !strings.Contains(d, "Answer in Chinese") {
			t.Fatalf("agent %q's digest lacks the global memory:\n%s", agent, d)
		}
	}
	f, err := view()
	if err != nil {
		t.Fatal(err)
	}
	for a, df := range f.DigestFor {
		for s := range df {
			if strings.HasPrefix(s, "project:") {
				t.Fatalf("DigestFor[%s] holds %s", a, s)
			}
		}
	}
	pd, err := ProjectDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pd, "Rules:\n- Deploy this project with make ship") {
		t.Fatalf("the project's digest:\n%s", pd)
	}
	if other, err := ProjectDigest(t.TempDir()); err != nil || other != "" {
		t.Fatalf("another folder's project digest: %q, %v", other, err)
	}
}

// A project's part is held to projectBudget as rendered, whole memories
// left out, and takes none of the global part's room.
func TestProjectDigestOwnBudget(t *testing.T) {
	at := fresh(t)
	old := projectBudget
	// 300 for the memories, beside the head every project's file has
	projectBudget = utf8.RuneCountInString(projectHead) + 300
	t.Cleanup(func() { projectBudget = old })
	dir := t.TempDir()
	globals := []string{}
	for i := range 50 {
		*at = at.Add(time.Minute)
		text := fmt.Sprintf("Global fact %02d: %s", i, strings.Repeat("x", 80))
		save(t, text, Fact, Global)
		globals = append(globals, text)
	}
	for i := range 10 {
		*at = at.Add(time.Minute)
		saveProject(t, dir, fmt.Sprintf("Project rule %02d: %s", i, strings.Repeat("y", 60)))
	}
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	f, err := view()
	if err != nil {
		t.Fatal(err)
	}
	part := f.Digest[ScopeOf(ProjectOf(dir))]
	// measured as its file is given it (ProjectDigest: projectHead and
	// the part, no "When working in" head): what is left out would not
	// have fitted
	pd, err := ProjectDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(pd); n > projectBudget || n < projectBudget-80 {
		t.Fatalf("the project's digest is %d characters, its budget %d:\n%s", n, projectBudget, pd)
	}
	if strings.Contains(part, "When working in") {
		t.Fatalf("the part has the agents' head:\n%s", part)
	}
	for _, line := range strings.Split(part, "\n")[1:] {
		if !strings.HasPrefix(line, "- Project rule ") || utf8.RuneCountInString(line) != utf8.RuneCountInString("- Project rule 00: ")+60 {
			t.Fatalf("a memory cut mid-way: %q", line)
		}
	}
	if !strings.HasSuffix(pd, part) || !strings.HasPrefix(pd, "## Project Memory\n\n") {
		t.Fatalf("ProjectDigest:\n%s", pd)
	}
	// the global part has its whole room, as with no project at all
	body := bodyOf(func() string { d, _ := Digest(""); return d }())
	if n := utf8.RuneCountInString(body); n > 4000 || n < 3800 {
		t.Fatalf("the global part is %d characters, its room 4000", n)
	}
}

// What an agent saves for a project reaches the project's digest when it
// is published, never at the save itself.
func TestProjectDigestChangesOnlyWhenPublished(t *testing.T) {
	fresh(t)
	dir := t.TempDir()
	saveProject(t, dir, "Run the tests with make test")
	if d, err := ProjectDigest(dir); err != nil || d != "" {
		t.Fatalf("unpublished project digest %q, %v", d, err)
	}
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	d, err := ProjectDigest(dir)
	if err != nil || !strings.Contains(d, "make test") {
		t.Fatalf("published: %q, %v", d, err)
	}
	saveProject(t, dir, "Lint with make lint")
	if d2, _ := ProjectDigest(dir); d2 != d {
		t.Fatalf("a save changed the project's digest:\n%s", d2)
	}
	if changed, err := Publish(); err != nil || !changed {
		t.Fatalf("publish: %v, %v", changed, err)
	}
	if d2, _ := ProjectDigest(dir); !strings.Contains(d2, "make lint") || !strings.Contains(d2, "make test") {
		t.Fatalf("after publish:\n%s", d2)
	}
}

// The why switch reaches projects' digests too.
func TestProjectDigestOmitWhy(t *testing.T) {
	fresh(t)
	dir := t.TempDir()
	saveProject(t, dir, "Ship from the main branch", "the CI only runs there")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	if d, _ := ProjectDigest(dir); !strings.Contains(d, "- Ship from the main branch (why: the CI only runs there)") {
		t.Fatalf("with why:\n%s", d)
	}
	if changed, err := SetDigestOmitWhy(true); err != nil || !changed {
		t.Fatalf("omit why: %v, %v", changed, err)
	}
	d, _ := ProjectDigest(dir)
	if strings.Contains(d, "why:") || !strings.Contains(d, "- Ship from the main branch") {
		t.Fatalf("without why:\n%s", d)
	}
	m, err := view()
	if err != nil || len(m.Memories) != 1 || m.Memories[0].Why != "the CI only runs there" {
		t.Fatalf("the memory's why wasn't kept: %v", err)
	}
}

// A digest published by a magpie that gave projects' parts in the agents'
// digests (DigestFor holding a project:) is not given as it is, and is
// published again at once, not a day later.
func TestOldMetaProjectPartsLeaveGlobal(t *testing.T) {
	fresh(t)
	dir := t.TempDir()
	p := ProjectOf(dir)
	scope := ScopeOf(p)
	const text = "Old project rule"
	if err := change(func(f *file) error {
		f.Memories = []*Memory{
			{ID: "m_proj", Text: text, Kind: Rule, Scope: scope, Status: Active, Origin: FromAgent, Created: now(), Updated: now()},
			{ID: "m_own", Text: "Codex keeps commits small", Kind: Rule, Scope: "agent:codex", Status: Active, Origin: FromAgent, Created: now(), Updated: now()},
		}
		f.Projects = map[string]*Project{p.Key: p}
		f.Digest = map[string]string{scope: "Rules:\n- " + text}
		f.DigestFor = map[string]map[string]string{"codex": {scope: "Rules:\n- " + text, "agent:codex": "Rules:\n- Codex keeps commits small"}}
		f.Published = now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if d, _ := Digest("codex"); strings.Contains(d, text) || !strings.Contains(d, "Codex keeps commits small") {
		t.Fatalf("an old DigestFor's project part was given:\n%s", d)
	}
	changed, err := PublishDue()
	if err != nil || !changed {
		t.Fatalf("published within the day: %v, %v", changed, err)
	}
	f, err := view()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.DigestFor["codex"][scope]; ok {
		t.Fatalf("DigestFor still holds the project: %v", f.DigestFor)
	}
	if f.Digest[scope] != "Rules:\n- "+text {
		t.Fatalf("the project's own part: %q", f.Digest[scope])
	}
	if changed, _ := PublishDue(); changed {
		t.Fatal("published again within the day once clean")
	}
}

// On Windows a folder's project recorded with its drive or folders in
// another case is found.
func TestProjectDigestDriveCase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("folders' case matters here")
	}
	fresh(t)
	dir := t.TempDir()
	own := ProjectOf(dir)
	other := &Project{Key: "dir:" + strings.ToUpper(strings.TrimPrefix(own.Key, "dir:")), Name: own.Name, Roots: []string{strings.ToUpper(dir)}}
	if other.Key == own.Key {
		t.Fatal("the key has no letter to change")
	}
	if _, _, err := Save(Input{Text: str("Found whatever the case"), Kind: str(Rule), Scope: str(ScopeOf(other))}, FromAgent, nil, other); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	if d, err := ProjectDigest(dir); err != nil || !strings.Contains(d, "Found whatever the case") {
		t.Fatalf("not found: %q, %v", d, err)
	}
}

// Memory that can't be read is an error, never an empty project digest:
// the caller keeps what the file has.
func TestProjectDigestUnreadable(t *testing.T) {
	fresh(t)
	if err := os.WriteFile(Path(), []byte(`{"version":1,"memories":[{"id":"m_1","text":"kept`), 0o600); err != nil {
		t.Fatal(err)
	}
	if d, err := ProjectDigest(t.TempDir()); err == nil {
		t.Fatalf("an unreadable memory gave %q", d)
	}
	if d, err := ProjectDigest(""); err != nil || d != "" {
		t.Fatalf("no folder: %q, %v", d, err)
	}
}

// The project digest's head names neither this app nor a vendor: it goes
// to every agent's model vendor.
func TestProjectDigestHeadNamesNoOne(t *testing.T) {
	for _, name := range []string{"magpie", "claude", "codex", "openai", "anthropic", "gemini", "google", "cursor"} {
		if strings.Contains(strings.ToLower(projectHead), name) {
			t.Errorf("the head names %s", name)
		}
	}
}

// An older magpie's meta.json, with a project's part in Digest beside the
// global one, no DigestFor and no DigestVersion, published an hour ago,
// is published again at once: the agents' files lose the project's part
// on the first sync, not a day later.
func TestOldMetaDigestOnlyPublishedAtOnce(t *testing.T) {
	at := fresh(t)
	dir := t.TempDir()
	p := ProjectOf(dir)
	scope := ScopeOf(p)
	const text = "Old project rule"
	if err := change(func(f *file) error {
		f.Memories = []*Memory{
			{ID: "m_proj", Text: text, Kind: Rule, Scope: scope, Status: Active, Origin: FromAgent, Created: now(), Updated: now()},
			{ID: "m_glob", Text: "Answer in Chinese", Kind: Preference, Scope: Global, Status: Active, Origin: FromUser, Created: now(), Updated: now()},
		}
		f.Projects = map[string]*Project{p.Key: p}
		f.Digest = map[string]string{Global: "Preferences:\n- Answer in Chinese", scope: "Rules:\n- " + text}
		f.DigestFor = nil
		f.DigestVersion = 0
		f.Published = now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	*at = at.Add(time.Hour)
	changed, err := PublishDue()
	if err != nil || !changed {
		t.Fatalf("an old meta.json an hour after its publish: %v, %v", changed, err)
	}
	f, err := view()
	if err != nil {
		t.Fatal(err)
	}
	if f.DigestVersion != digestVersion {
		t.Fatalf("DigestVersion %d", f.DigestVersion)
	}
	for _, a := range []string{"", "codex"} {
		if d, _ := Digest(a); strings.Contains(d, text) || strings.Contains(d, "When working in") || !strings.Contains(d, "Answer in Chinese") {
			t.Fatalf("agent %q's digest:\n%s", a, d)
		}
	}
	if pd, _ := ProjectDigest(dir); !strings.Contains(pd, text) {
		t.Fatalf("the project's own digest:\n%s", pd)
	}
	if changed, _ := PublishDue(); changed {
		t.Fatal("published again within the day once on the new version")
	}
}
