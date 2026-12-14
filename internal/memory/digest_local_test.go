package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDigestOmitsProjectsMissingHere(t *testing.T) {
	fresh(t)
	p := &Project{Key: "github.com/u/remote", Roots: []string{filepath.Join(t.TempDir(), "missing")}}
	m, _, err := Save(Input{Text: str("Remote project deployment procedure"), Kind: str(Procedure), Scope: str(ScopeOf(p))}, FromAgent, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	save(t, "Answer in Chinese", Preference, Global)
	save(t, "Keep codex commits small", Rule, "agent:codex")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	d, err := Digest("codex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(d, m.Text) || strings.Contains(d, p.Roots[0]) {
		t.Fatalf("digest includes a project whose roots are all missing here:\n%s", d)
	}
	for _, want := range []string{"Preferences:\n- Answer in Chinese", "Only for you:\nRules:\n- Keep codex commits small"} {
		if !strings.Contains(d, want) {
			t.Errorf("digest lacks %q:\n%s", want, d)
		}
	}
}

// A project's part, published before projects' parts were fitted on
// their own, is in no agent's digest, wherever its folders are: it goes
// into the project's own file (ProjectDigest). The agent's own and the
// global parts stay, and another agent's own is never given.
func TestDigestProjectsHere(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing")
	for _, tt := range []struct {
		name    string
		project *Project
	}{
		{"directory", &Project{Roots: []string{root}}},
		{"all missing", &Project{Roots: []string{missing}}},
		{"no roots", &Project{}},
		{"no metadata", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &file{
				Projects: map[string]*Project{"github.com/u/project": tt.project},
				Digest: map[string]string{
					Global:                         "Preferences:\n- Answer in Chinese",
					"project:github.com/u/project": "Facts:\n- Project deployment procedure",
					"agent:codex":                  "Rules:\n- Keep codex commits small",
					"agent:claude":                 "Rules:\n- Keep claude commits small",
				},
			}
			d := digestOf(f, "codex")
			if strings.Contains(d, "Project deployment procedure") || strings.Contains(d, "When working in ") {
				t.Fatalf("a project's part is in an agent's digest:\n%s", d)
			}
			for _, want := range []string{"Preferences:\n- Answer in Chinese", "Only for you:\nRules:\n- Keep codex commits small"} {
				if !strings.Contains(d, want) {
					t.Errorf("digest lacks %q:\n%s", want, d)
				}
			}
			if strings.Contains(d, "Keep claude commits small") {
				t.Fatal("codex received another agent's memories")
			}
			f.Digest = map[string]string{"project:github.com/u/project": f.Digest["project:github.com/u/project"]}
			if d := digestOf(f, "codex"); d != "" {
				t.Fatalf("only a project's part should give an empty digest:\n%s", d)
			}
		})
	}
}

func TestDigestStoredProjectsHere(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "meta"
		if legacy {
			name = "memory.json"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			root := filepath.Join(t.TempDir(), "checkout")
			const scope = "project:github.com/u/remote"
			const text = "Remote project deployment procedure"
			secs := map[string]string{Global: "Preferences:\n- Answer in Chinese", scope: "How things are done:\n- " + text}
			f := &file{
				Version: 1, Published: now(),
				Projects: map[string]*Project{"github.com/u/remote": {Key: "github.com/u/remote", Roots: []string{root}}},
				Memories: []*Memory{{ID: "m_remote", Text: text, Kind: Procedure, Scope: scope, Status: Active, Origin: FromAgent, Created: now(), Updated: now()}},
				Digest:   secs,
				DigestFor: map[string]map[string]string{"codex": {
					Global: secs[Global], scope: secs[scope], "agent:codex": "Rules:\n- Keep codex commits small",
				}},
			}
			if legacy {
				b, err := json.Marshal(f)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(Path(), b, 0o600); err != nil {
					t.Fatal(err)
				}
			} else if err := change(func(current *file) error {
				current.Memories, current.Projects = f.Memories, f.Projects
				current.Digest, current.DigestFor, current.Published = f.Digest, f.DigestFor, f.Published
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// the project's part, in Digest and in an old DigestFor, is in
			// no agent's digest whether its folder is here or not
			check := func() {
				t.Helper()
				for _, agent := range []string{"", "codex", "claude"} {
					d, err := Digest(agent)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(d, text) || !strings.Contains(d, "Answer in Chinese") || strings.Contains(d, "Keep codex commits small") != (agent == "codex") {
						t.Fatalf("agent %q:\n%s", agent, d)
					}
				}
			}
			check()
			metaBefore := readFile(t, in(metaName))
			bundle, err := Collect()
			if err != nil || bundle == nil || len(bundle.Memories) != 1 || bundle.Memories[0].Text != text || bundle.Projects["github.com/u/remote"] == nil || !slices.Equal(bundle.Projects["github.com/u/remote"].Roots, []string{root}) {
				t.Fatalf("remote data missing from sync: %+v, %v", bundle, err)
			}
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			check()
			if err := os.Remove(root); err != nil {
				t.Fatal(err)
			}
			check()
			stored, err := view()
			if err != nil {
				t.Fatal(err)
			}
			if stored.Digest[scope] != secs[scope] || stored.DigestFor["codex"][scope] != secs[scope] || !stored.Published.Equal(f.Published) || readFile(t, in(metaName)) != metaBefore {
				t.Fatal("rendering changed the published digests")
			}
			after, err := Collect()
			if err != nil || after.Hash() != bundle.Hash() {
				t.Fatalf("rendering changed the synced data: %v", err)
			}
			other := computer{filepath.Join(t.TempDir(), "memory.json")}
			other.use(t)
			if changed, err := Put(after); err != nil || !changed {
				t.Fatalf("sync to another computer: %v, %v", changed, err)
			}
			if _, err := Publish(); err != nil {
				t.Fatal(err)
			}
			if copied, err := Collect(); err != nil || copied.Hash() != bundle.Hash() {
				t.Fatalf("sync and republish lost remote data: %v", err)
			}
		})
	}
}

// A project's part is fitted on its own, to projectBudget, kept in Digest
// under its scope whether its folder is here or not (a project synced from
// another computer), and in no agent's digest or DigestFor.
func TestPublishKeepsRemoteProjectBudget(t *testing.T) {
	fresh(t)
	old, oldProject := allBudget, projectBudget
	allBudget, projectBudget = 500, utf8.RuneCountInString(projectHead)+400
	t.Cleanup(func() { allBudget, projectBudget = old, oldProject })
	p := &Project{Key: "github.com/u/remote", Roots: []string{filepath.Join(t.TempDir(), "missing")}}
	for _, text := range []string{strings.Repeat("remote", 40), strings.Repeat("another", 35)} {
		if _, _, err := Save(Input{Text: str(text), Kind: str(Fact), Scope: str(ScopeOf(p))}, FromAgent, nil, p); err != nil {
			t.Fatal(err)
		}
	}
	save(t, "Answer in Chinese", Preference, Global)
	save(t, "Keep codex commits small", Rule, "agent:codex")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	f, err := view()
	if err != nil {
		t.Fatal(err)
	}
	part := f.Digest[ScopeOf(p)]
	if part == "" || strings.Contains(part, strings.Repeat("remote", 40)) && strings.Contains(part, strings.Repeat("another", 35)) {
		t.Fatalf("remote scope was dropped or exceeded its budget: %q", part)
	}
	if n := utf8.RuneCountInString(projectHead + part); n > projectBudget {
		t.Fatalf("the project's digest is %d characters, budget %d", n, projectBudget)
	}
	if _, ok := f.DigestFor["codex"][ScopeOf(p)]; ok {
		t.Fatalf("codex's published digest holds the project: %v", f.DigestFor["codex"])
	}
	for _, agent := range []string{"", "codex"} {
		secs := f.Digest
		if agent != "" {
			secs = f.DigestFor[agent]
		}
		if n := utf8.RuneCountInString(strings.Join(compose(f, secs, agent), "\n\n")); agent != "" && n > 500 {
			t.Fatalf("agent %q: published %d characters, budget 500", agent, n)
		}
		if d := digestOf(f, agent); strings.Contains(d, p.Roots[0]) || strings.Contains(d, "remote") || !strings.Contains(d, "Answer in Chinese") {
			t.Fatalf("agent %q: local digest:\n%s", agent, d)
		}
	}
}
