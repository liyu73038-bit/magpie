package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/settings"
)

func TestMemoryRegisteredProjects(t *testing.T) {
	h := sandboxHome(t)
	repo := filepath.Join(h, "repo")
	child := filepath.Join(repo, "vps相关")
	other := filepath.Join(repo, "notes")
	for _, dir := range []string{settings.Dir(), filepath.Join(repo, ".git", "objects"), filepath.Join(repo, ".git", "refs"), child, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := library.Library{Projects: []*library.Project{{Dir: child}, {Dir: other}, {Dir: filepath.Join(repo, "missing")}}}
	b, err := json.Marshal(lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "library.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	key := func(d string) string { return "dir:" + filepath.ToSlash(d) }
	check := func(ps map[string]*memory.Project, dir string) {
		t.Helper()
		p := ps[key(dir)]
		if p == nil || p.Key != key(dir) || p.Name != filepath.Base(dir) || !slices.Equal(p.Roots, []string{dir}) {
			t.Fatalf("project for %s = %+v", dir, p)
		}
	}
	v, err := readMemory()
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Memories) != 0 || len(v.Projects) != 2 {
		t.Fatalf("empty library: %+v", v)
	}
	check(v.Projects, child)
	check(v.Projects, other)
	meta := filepath.Join(memory.Dir(), "meta.json")
	if _, err := os.Stat(meta); !os.IsNotExist(err) {
		t.Fatalf("opening Memory wrote metadata: %v", err)
	}

	mux := http.NewServeMux()
	memoryRoutes(mux)
	post := func(body map[string]string, want int) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/memory", strings.NewReader(string(b))))
		if rec.Code != want {
			t.Fatalf("save: %d %s", rec.Code, rec.Body)
		}
	}
	stored := func() map[string]*memory.Project {
		t.Helper()
		b, err := os.ReadFile(meta)
		if err != nil {
			t.Fatal(err)
		}
		var data struct{ Projects map[string]*memory.Project }
		if err := json.Unmarshal(b, &data); err != nil {
			t.Fatal(err)
		}
		return data.Projects
	}
	text := "Check the proxy configuration."
	m, _, err := memory.Save(memory.Input{Text: &text}, memory.FromUser, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := "project:" + key(child)
	post(map[string]string{"id": m.ID, "scope": scope, "text": ""}, http.StatusBadRequest)
	if len(stored()) != 0 {
		t.Fatal("a rejected edit registered its destination")
	}
	post(map[string]string{"id": m.ID, "scope": scope}, http.StatusOK)
	if got, err := memory.Get(m.ID); err != nil || got.Scope != scope || got.Text != text {
		t.Fatalf("moved memory: %+v, %v", got, err)
	}
	ps := stored()
	check(ps, child)
	if len(ps) != 1 {
		t.Fatalf("saving one project registered others: %v", ps)
	}
	post(map[string]string{"text": "Keep drafts here.", "scope": "project:" + key(other)}, http.StatusOK)
	check(stored(), other)
}

func TestMemoryProjectPickerPreservesSavedProject(t *testing.T) {
	h := sandboxHome(t)
	dir := filepath.Join(h, "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := library.AddProject(dir); err != nil {
		t.Fatal(err)
	}
	p := memory.ProjectOf(dir)
	p.Name, p.Roots = "My notes", []string{filepath.Join(h, "old")}
	if err := memory.NoteProject(p); err != nil {
		t.Fatal(err)
	}
	v, err := readMemory()
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Projects[p.Key]; got == nil || got.Name != p.Name || !slices.Equal(got.Roots, []string{p.Roots[0], dir}) {
		t.Fatalf("picker: %+v", got)
	}
	_, saved, err := memory.All()
	if err != nil || saved[p.Key] == nil || !slices.Equal(saved[p.Key].Roots, p.Roots) {
		t.Fatalf("the picker changed the cached project: %+v, %v", saved[p.Key], err)
	}
}

func TestMemoryProjectAgentsKeepInstructions(t *testing.T) {
	dir := filepath.Join(sandboxHome(t), "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := library.AddProject(dir); err != nil {
		t.Fatal(err)
	}
	shared := "Check the build."
	if _, err := library.ProjectInstructions(dir, library.ProjectInstr{Text: &shared}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	for _, agents := range [][]string{{"claude", "codex"}, {}} {
		b, err := json.Marshal(map[string]any{"dir": dir, "agents": agents})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/projects/instructions", strings.NewReader(string(b))))
		var v library.View
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || len(v.Projects) != 1 {
			t.Fatalf("switch agents: %d %s", rec.Code, rec.Body)
		}
		got := v.Projects[0]
		if got.Instr != shared || !slices.Equal(got.InstrAgents, agents) {
			t.Fatalf("instructions after switching: %+v", got)
		}
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if len(agents) == 0 && os.IsNotExist(err) {
				continue
			}
			if err != nil || len(agents) == 0 || !strings.Contains(string(b), shared) {
				t.Errorf("%s with %v: %q, %v", name, agents, b, err)
			}
		}
	}
}

// The Memory tab's Select acts on the memories picked at once
// (RealZeroP27 on X): /api/memory/status keeps the ones to review and
// answers with the tab as it is now; deleting several goes through
// /api/memory/remove. A request naming none, or a status that isn't
// one, is refused and changes nothing.
func TestMemoryStatusRouteActsOnSome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	memoryRoutes(mux)
	post := func(path, body string) (int, memoryView) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		var v memoryView
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
				t.Fatalf("%s: %s", path, rec.Body)
			}
		}
		return rec.Code, v
	}
	var ids []string
	for _, text := range []string{"Prefers pnpm.", "Ships on Fridays.", "Answers in Chinese."} {
		kind, scope, st := memory.Preference, memory.Global, memory.Candidate
		m, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope, Status: &st}, memory.FromInferred, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	statuses := func(v memoryView) map[string]string {
		out := map[string]string{}
		for _, m := range v.Memories {
			out[m.ID] = m.Status
		}
		return out
	}

	code, v := post("/api/memory/status", `{"ids":["`+ids[0]+`","`+ids[1]+`"],"status":"active"}`)
	if code != 200 {
		t.Fatalf("keep: %d", code)
	}
	if s := statuses(v); s[ids[0]] != "active" || s[ids[1]] != "active" || s[ids[2]] != "candidate" {
		t.Fatalf("after keeping two: %v", s)
	}
	if code, _ := post("/api/memory/status", `{"ids":[],"status":"active"}`); code != 400 {
		t.Fatalf("none named: %d", code)
	}
	if code, _ := post("/api/memory/status", `{"ids":["`+ids[2]+`"],"status":"gone"}`); code != 400 {
		t.Fatalf("a bad status: %d", code)
	}
	if m, _ := memory.Get(ids[2]); m.Status != memory.Candidate {
		t.Fatalf("a refused request changed it: %s", m.Status)
	}

	code, v = post("/api/memory/remove", `{"ids":["`+ids[0]+`","`+ids[2]+`"]}`)
	if code != 200 {
		t.Fatalf("remove: %d", code)
	}
	if s := statuses(v); len(s) != 1 || s[ids[1]] != "active" {
		t.Fatalf("after removing two: %v", s)
	}
}

// The Memory tab's numbers come from /api/memory/stats: the last 7 or 30
// days, today last, with what was saved counted today. Any other range
// is refused.
func TestMemoryStatsRoute(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	memoryRoutes(mux)
	text := "Prefers pnpm."
	if _, _, err := memory.Save(memory.Input{Text: &text}, memory.FromUser, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{7, 30} {
		rec := httptest.NewRecorder()
		path := "/api/memory/stats"
		if n == 30 {
			path += "?days=30"
		}
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		var r memory.Report
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &r) != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		if len(r.Days) != n || r.Active != 1 || r.Since == "" {
			t.Fatalf("%s: %d days, %d active, since %q", path, len(r.Days), r.Active, r.Since)
		}
		if last := r.Days[n-1]; !last.Recorded || last.Created[memory.FromUser] != 1 {
			t.Fatalf("%s: today %+v", path, last)
		}
	}
	for _, bad := range []string{"9", "0", "x", "400"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/memory/stats?days="+bad, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("days=%s: %d", bad, rec.Code)
		}
	}
}

// #7780: POST /api/memory/digest accepts {"omitWhy": true/false}, keeps
// stored rationale in GET /api/memory, and updates published digests.
func TestMemoryDigestOmitWhyRoute(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	memoryRoutes(mux)

	text, kind, scope, why := "Prefer pnpm.", memory.Preference, memory.Global, "faster installs"
	if _, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope, Why: &why}, memory.FromUser, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Publish(); err != nil {
		t.Fatal(err)
	}

	req := func(method, path, body string) (int, memoryView) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		var v memoryView
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
				t.Fatalf("%s %s: %s", method, path, rec.Body)
			}
		}
		return rec.Code, v
	}

	code, v := req("GET", "/api/memory", "")
	if code != 200 || v.DigestOmitWhy {
		t.Fatalf("initial GET /api/memory: code=%d omitWhy=%v", code, v.DigestOmitWhy)
	}

	code, v = req("POST", "/api/memory/digest", `{"omitWhy":true}`)
	if code != 200 || !v.DigestOmitWhy || !v.Digest {
		t.Fatalf("omitWhy=true: code=%d digest=%v omitWhy=%v", code, v.Digest, v.DigestOmitWhy)
	}
	if len(v.Memories) != 1 || v.Memories[0].Why != why {
		t.Fatalf("stored Why not preserved in Memory tab view: %+v", v.Memories)
	}
	if d, err := memory.Digest("claude"); err != nil || strings.Contains(d, "(why:") || !strings.Contains(d, "Prefer pnpm.") {
		t.Fatalf("digest after omitWhy=true: %q (%v)", d, err)
	}

	code, v = req("POST", "/api/memory/digest", `{"omitWhy":false}`)
	if code != 200 || v.DigestOmitWhy {
		t.Fatalf("omitWhy=false: code=%d omitWhy=%v", code, v.DigestOmitWhy)
	}
	if d, err := memory.Digest("claude"); err != nil || !strings.Contains(d, "(why: faster installs)") {
		t.Fatalf("digest after omitWhy=false: %q (%v)", d, err)
	}

	if code, _ := req("POST", "/api/memory/digest", `{}`); code != http.StatusBadRequest {
		t.Fatalf("empty body: code=%d, want 400", code)
	}
}

// The Memory tab's Add takes a new memory's place from /api/memory's
// globalKinds, so it is the rule memory_save keeps (memory.DefaultScope,
// #8188), not a copy of it.
func TestMemoryRouteNamesGlobalKinds(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	memoryRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/memory", nil))
	var v struct {
		GlobalKinds []string `json:"globalKinds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); rec.Code != 200 || err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(v.GlobalKinds, memory.GlobalKinds) || len(v.GlobalKinds) == 0 {
		t.Fatalf("globalKinds %v, want %v", v.GlobalKinds, memory.GlobalKinds)
	}
}
