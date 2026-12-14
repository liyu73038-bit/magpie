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
	"github.com/yetone/magpie/internal/memory"
)

// What switching memory off for the instructions left undone (here a
// project's folder away, its memories in its files neither updated nor
// taken out) comes back in the answer's problems, the tab's own fields
// beside it as before.
func TestMemoryDigestRouteSaysItsProblems(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	memoryRoutes(mux)

	dir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := library.AddProject(dir); err != nil {
		t.Fatal(err)
	}
	text, agents := "Use pnpm.", []string{"claude"}
	if _, err := library.ProjectInstructions(dir, library.ProjectInstr{Text: &text, Agents: &agents}); err != nil {
		t.Fatal(err)
	}
	away := dir + "-away"
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Rename(away, dir) })

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/memory/digest", strings.NewReader(`{"on":false}`)))
	var v struct {
		Memories []*memory.Memory  `json:"memories"`
		Digest   bool              `json:"digest"`
		Problems []library.Problem `json:"problems"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if v.Digest || v.Memories == nil {
		t.Errorf("the tab's fields: %s", rec.Body)
	}
	said := false
	for _, p := range v.Problems {
		said = said || strings.Contains(p.Error, "can't be reached")
	}
	if !said {
		t.Fatalf("problems not said: %s", rec.Body)
	}
}
