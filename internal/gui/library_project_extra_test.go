package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// A project's own instructions for one agent (#9665) are sent as extra on
// projects/instructions, the field instructions/save already takes an
// agent's user-wide additions in: both reach the library through the one
// request struct, neither shadowing the other.
func TestProjectInstructionsExtraThroughTheHandler(t *testing.T) {
	h := sandboxHome(t)
	dir := filepath.Join(h, "work", "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mux := Handler(nil, nil)
	post := func(path string, body any) {
		t.Helper()
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, b, rec.Code, rec.Body)
		}
	}
	project := func() library.ProjectView {
		t.Helper()
		v, err := library.Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range v.Projects {
			if p.Dir == dir {
				return p
			}
		}
		t.Fatalf("no project %s", dir)
		return library.ProjectView{}
	}
	file := filepath.Join(dir, ".claude", "rules", "magpie.md")

	// the user-wide additions save as before
	post("/api/library/instructions/save", map[string]any{"extra": map[string]string{"claude": "User-wide, Claude only."}})
	s, err := library.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Instructions.Extra["claude"]; got != "User-wide, Claude only." {
		t.Errorf("instructions/save extra = %q", got)
	}

	post("/api/library/projects/add", map[string]any{"dir": dir})
	post("/api/library/projects/instructions", map[string]any{"dir": dir, "extra": map[string]string{"claude": "This project, Claude only."}})
	b, err := os.ReadFile(file)
	if err != nil || string(b) != "This project, Claude only.\n" {
		t.Errorf("%s = %q, %v", file, b, err)
	}
	if p := project(); p.InstrExtra["claude"] != "This project, Claude only." || p.Instr != "" || len(p.InstrAgents) != 0 {
		t.Errorf("project: %q %v %v", p.InstrExtra, p.Instr, p.InstrAgents)
	}
	// the text alone leaves the agent's own, and the agent's own is not
	// the user-wide one
	post("/api/library/projects/instructions", map[string]any{"dir": dir, "instr": "Shared here."})
	if p := project(); p.InstrExtra["claude"] != "This project, Claude only." || p.Instr != "Shared here." {
		t.Errorf("after the text: %q %q", p.InstrExtra, p.Instr)
	}
	if s, _ := library.Snapshot(); s.Instructions.Extra["claude"] != "User-wide, Claude only." {
		t.Errorf("the user-wide addition = %q", s.Instructions.Extra["claude"])
	}
	post("/api/library/projects/instructions", map[string]any{"dir": dir, "extra": map[string]string{"claude": ""}})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v", file, err)
	}
	if p := project(); len(p.InstrExtra) != 0 || p.Instr != "Shared here." {
		t.Errorf("after clearing: %q %q", p.InstrExtra, p.Instr)
	}

	// an agent with no file of its own is turned away
	b2, _ := json.Marshal(map[string]any{"dir": dir, "extra": map[string]string{"codex": "x"}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/projects/instructions", strings.NewReader(string(b2))))
	if rec.Code == http.StatusOK {
		t.Errorf("codex was taken: %s", rec.Body)
	}
}
