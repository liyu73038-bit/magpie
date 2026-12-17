package memory

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// ProjectOf finds the nearest repository or Library project, falling back
// to the folder itself. A repository keeps its remote or main checkout
// key even when registered, so its clones and worktrees still share it.
func ProjectOf(dir string) *Project {
	dir = strings.TrimSpace(dir)
	if dir == "" || !filepath.IsAbs(dir) {
		return nil
	}
	dir = filepath.Clean(dir)
	root, common := projectRoot(dir)
	if common == "" {
		return &Project{Key: "dir:" + filepath.ToSlash(root), Name: filepath.Base(root), Roots: []string{root}}
	}
	if u := originURL(filepath.Join(common, "config")); u != "" {
		if key := RemoteKey(u); key != "" {
			return &Project{Key: key, Name: lastPart(key), Roots: []string{root}}
		}
	}
	// a repository with no remote is its main checkout's folder: a
	// worktree's common git folder is <main>/.git
	main := root
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	return &Project{Key: "dir:" + filepath.ToSlash(main), Name: filepath.Base(main), Roots: []string{root}}
}

// Read just the registered folders here: library itself imports memory.
// A missing or unreadable list leaves the usual git discovery in place.
func libraryProjectDirs() []string {
	path := filepath.Join(appdir.Config(), "library.json")
	dirs, err := filememo.ReadNow("memory project folders", path, func(b []byte) ([]string, error) {
		var l struct {
			Projects []struct {
				Dir string `json:"dir"`
			} `json:"projects"`
		}
		if err := json.Unmarshal(edit.TrimBOM(b), &l); err != nil {
			return nil, err
		}
		var dirs []string
		for _, p := range l.Projects {
			if filepath.IsAbs(p.Dir) {
				dirs = append(dirs, filepath.Clean(p.Dir))
			}
		}
		return dirs, nil
	})
	if err != nil {
		return nil
	}
	return dirs
}

// projectRoot stops before a parent repository can claim a registered
// subfolder. Only a repository has a common git directory.
func projectRoot(dir string) (root, common string) {
	dirs := libraryProjectDirs()
	for d := dir; ; {
		p := filepath.Join(d, ".git")
		git, common, err := provider.GitAt(p)
		if err != nil {
			// An unreadable .git stops discovery here.
			return d, p
		}
		if git == "yes" {
			return d, common
		}
		for _, registered := range dirs {
			if d == registered || runtime.GOOS == "windows" && strings.EqualFold(d, registered) {
				return registered, ""
			}
		}
		up := filepath.Dir(d)
		if git == "no" || up == d {
			// A malformed gitfile stops git's walk too.
			return dir, ""
		}
		d = up
	}
}

// originURL is the url of [remote "origin"] in a git config file, else of
// the first remote it has.
func originURL(config string) string {
	f, err := os.Open(config)
	if err != nil {
		return ""
	}
	defer f.Close()
	section, first, origin := "", "", ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Join(strings.Fields(strings.Trim(line, "[]")), " "))
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.HasPrefix(section, "remote ") || strings.ToLower(strings.TrimSpace(k)) != "url" {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if first == "" {
			first = v
		}
		if section == `remote "origin"` && origin == "" {
			origin = v
		}
	}
	if origin != "" {
		return origin
	}
	return first
}

// RemoteKey is a git remote's address as a project key, the same for each
// way of writing it: https://github.com/a/b.git, git@github.com:a/b and
// ssh://git@github.com/a/b all are github.com/a/b. "" for a local path.
func RemoteKey(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if i := strings.Index(u, "://"); i >= 0 {
		scheme := strings.ToLower(u[:i])
		if scheme == "file" {
			return ""
		}
		u = u[i+3:]
		if at := strings.LastIndex(strings.SplitN(u, "/", 2)[0], "@"); at >= 0 {
			u = u[at+1:]
		}
		host, path, _ := strings.Cut(u, "/")
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h // a port
		}
		u = host + "/" + path
	} else if host, path, ok := strings.Cut(u, ":"); ok && !strings.Contains(host, "/") && len(host) > 1 {
		// scp-like: [user@]host:path (a one-letter host is a Windows drive)
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		u = host + "/" + strings.TrimPrefix(path, "/")
	} else {
		return ""
	}
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	host, path, _ := strings.Cut(u, "/")
	if host == "" || path == "" {
		return ""
	}
	return strings.ToLower(host) + "/" + path
}

func lastPart(key string) string {
	key = strings.TrimRight(key, "/")
	if i := strings.LastIndex(key, "/"); i >= 0 {
		return key[i+1:]
	}
	return key
}

// ScopeOf is the scope of a project's memories.
func ScopeOf(p *Project) string {
	if p == nil || p.Key == "" {
		return ""
	}
	return "project:" + p.Key
}
