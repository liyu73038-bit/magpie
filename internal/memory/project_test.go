package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
)

func TestRemoteKey(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/yetone/magpie.git":        "github.com/yetone/magpie",
		"https://GitHub.com/yetone/magpie/":           "github.com/yetone/magpie",
		"git@github.com:yetone/magpie.git":            "github.com/yetone/magpie",
		"ssh://git@github.com:22/yetone/magpie":       "github.com/yetone/magpie",
		"https://user:tok@gitlab.example.com/g/sub/r": "gitlab.example.com/g/sub/r",
		"file:///srv/repos/x.git":                     "",
		"/srv/repos/x.git":                            "",
		`C:\repos\x`:                                  "",
		"":                                            "",
	} {
		if got := RemoteKey(in); got != want {
			t.Errorf("RemoteKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func put(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gitInit lays out at dotGit what git looks for in a repository's .git
// (provider.GitAt), as git init does: a HEAD, objects and refs.
func gitInit(t *testing.T, dotGit string) {
	t.Helper()
	put(t, filepath.Join(dotGit, "HEAD"), "ref: refs/heads/main\n")
	for _, d := range []string{"objects", "refs/heads"} {
		if err := os.MkdirAll(filepath.Join(dotGit, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func registerProjects(t *testing.T, dirs ...string) {
	t.Helper()
	var projects []map[string]string
	for _, dir := range dirs {
		projects = append(projects, map[string]string{"dir": dir})
	}
	b, err := json.Marshal(map[string]any{"projects": projects})
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(appdir.Config(), "library.json"), "\ufeff"+string(b))
}

func TestProjectOfRegisteredFolders(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := filepath.Join(t.TempDir(), "repo")
	gitInit(t, filepath.Join(repo, ".git"))
	put(t, filepath.Join(repo, ".git", "config"), "[remote \"origin\"]\nurl = https://github.com/org/repo.git\n")
	child := filepath.Join(repo, "Tools")
	nested := filepath.Join(child, "site")
	inner := filepath.Join(child, "clone")
	gitInit(t, filepath.Join(inner, ".git"))
	put(t, filepath.Join(inner, ".git", "config"), "[remote \"origin\"]\nurl = git@github.com:org/clone.git\n")
	plain := filepath.Join(t.TempDir(), "notes")
	registerProjects(t, repo, child, nested, plain, "", "relative")
	check := func(dir, root, key string) {
		t.Helper()
		p := ProjectOf(dir)
		if p == nil || p.Key != key || p.Name != filepath.Base(root) || len(p.Roots) != 1 || p.Roots[0] != root {
			t.Errorf("ProjectOf(%q) = %+v, want root %q, key %q", dir, p, root, key)
		}
	}
	check(repo, repo, "github.com/org/repo")
	check(filepath.Join(repo, "Tools-old"), repo, "github.com/org/repo")
	check(child, child, "dir:"+filepath.ToSlash(child))
	deep := filepath.Join(child, "scripts", "bin")
	check(deep, child, "dir:"+filepath.ToSlash(child))
	check(filepath.Join(nested, "src"), nested, "dir:"+filepath.ToSlash(nested))
	check(filepath.Join(inner, "src"), inner, "github.com/org/clone")
	check(filepath.Join(plain, "drafts"), plain, "dir:"+filepath.ToSlash(plain))
	if runtime.GOOS == "windows" {
		check(strings.ToLower(filepath.ToSlash(deep)), child, "dir:"+filepath.ToSlash(child))
	} else {
		check(filepath.Join(repo, "tools"), repo, "github.com/org/repo")
	}

	// Removing a registration takes effect in the same process.
	registerProjects(t, repo)
	check(deep, repo, "github.com/org/repo")
	put(t, filepath.Join(appdir.Config(), "library.json"), `{"projects":[`)
	check(deep, repo, "github.com/org/repo")
}

// A clone, its worktree and a folder deep in either are one project.
func TestProjectOfIsTheRepository(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := t.TempDir()
	main := filepath.Join(d, "magpie")
	gitInit(t, filepath.Join(main, ".git"))
	put(t, filepath.Join(main, ".git", "config"), "[core]\n\tbare = false\n[remote \"upstream\"]\n\turl = git@github.com:other/fork.git\n[remote \"origin\"]\n\turl = https://github.com/yetone/magpie.git\n")
	wt := filepath.Join(d, "wt", "memory")
	put(t, filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "memory")+"\n")
	put(t, filepath.Join(main, ".git", "worktrees", "memory", "HEAD"), "ref: refs/heads/memory\n")
	put(t, filepath.Join(main, ".git", "worktrees", "memory", "commondir"), "../..\n")
	registerProjects(t, main, wt)
	deep := filepath.Join(wt, "internal", "memory")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{main, deep} {
		p := ProjectOf(dir)
		if p == nil || p.Key != "github.com/yetone/magpie" || p.Name != "magpie" {
			t.Fatalf("ProjectOf(%s) = %+v", dir, p)
		}
	}
	if p := ProjectOf(deep); p.Roots[0] != wt {
		t.Fatalf("the worktree's root is %v", p.Roots)
	}

	// no remote: the main checkout's folder, from its worktree too
	put(t, filepath.Join(main, ".git", "config"), "[core]\n\tbare = false\n")
	if p := ProjectOf(deep); p.Key != "dir:"+filepath.ToSlash(main) {
		t.Fatalf("with no remote: %+v", p)
	}
	// outside a repository: the folder itself
	plain := filepath.Join(d, "notes")
	if p := ProjectOf(plain); p.Key != "dir:"+filepath.ToSlash(plain) || ScopeOf(p) != "project:dir:"+filepath.ToSlash(plain) {
		t.Fatalf("a plain folder: %+v", p)
	}
	if ProjectOf("") != nil || ProjectOf("relative/x") != nil || ScopeOf(nil) != "" {
		t.Fatal("no folder made a project")
	}
}

// A .git git doesn't take for a repository, an empty folder say, is
// passed over as git passes it over: a folder under one is a project of
// its own, or of the repository above it. An empty .git folder in the
// temp folder's parent made every temp folder one project (#5995).
func TestProjectOfPassesAnEmptyGit(t *testing.T) {
	d := t.TempDir()
	plain := filepath.Join(d, "empty", "notes")
	if err := os.MkdirAll(filepath.Join(d, "empty", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if p := ProjectOf(plain); p.Key != "dir:"+filepath.ToSlash(plain) || p.Name != "notes" || p.Roots[0] != plain {
		t.Errorf("under an empty .git: %+v", p)
	}
	repo := filepath.Join(d, "magpie")
	gitInit(t, filepath.Join(repo, ".git"))
	put(t, filepath.Join(repo, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/yetone/magpie.git\n")
	inner := filepath.Join(repo, "web", "src")
	if err := os.MkdirAll(filepath.Join(repo, "web", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if p := ProjectOf(inner); p.Key != "github.com/yetone/magpie" || p.Roots[0] != repo {
		t.Errorf("under an empty .git in a repository: %+v", p)
	}
	// a .git file that names no repository, in a repository: git stops
	// there, in none
	put(t, filepath.Join(repo, "garbage", ".git"), "not a gitfile\n")
	garbage := filepath.Join(repo, "garbage", "sub")
	if p := ProjectOf(garbage); p.Key != "dir:"+filepath.ToSlash(garbage) {
		t.Errorf("under a .git file naming nothing: %+v", p)
	}
}

// A .git that can't be read is unknown: the walk ends there rather than
// passing it over into the repository above (#5995).
func TestProjectOfStopsAtAnUnreadableGit(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't read")
	}
	d := t.TempDir()
	repo := filepath.Join(d, "magpie")
	gitInit(t, filepath.Join(repo, ".git"))
	put(t, filepath.Join(repo, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/yetone/magpie.git\n")
	locked := filepath.Join(repo, "other", ".git")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(repo, "other", "src")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if p := ProjectOf(inner); p.Key == "github.com/yetone/magpie" || p.Roots[0] != filepath.Join(repo, "other") {
		t.Errorf("under an unreadable .git: %+v", p)
	}
}
