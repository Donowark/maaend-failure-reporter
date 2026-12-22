package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// MXU 2.14 publishes a complete set by renaming .mxu-export-<id> to
// <project>-<id>-<timestamp>. The ZIP basenames omit the id.
const pendingPrefix = ".mxu-export-"

var partNumber = regexp.MustCompile(`^[0-9]{2,}$`)
var exportName = regexp.MustCompile("(?i)^(.+-logs(?:-.+)?)-([A-Za-z0-9_]+)-([0-9]{8}-[0-9]{6})$")

type exportWatch struct {
	root string
	old  map[string]bool
	id   string
}
type exportProgress struct {
	path  string
	parts int
	bytes int64
	final bool
}

func directories(root string) ([]os.DirEntry, error) {
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return dirs, err
}
func watchExports(root string) (*exportWatch, error) {
	dirs, err := directories(root)
	if err != nil {
		return nil, err
	}
	w := &exportWatch{root: root, old: make(map[string]bool)}
	for _, d := range dirs {
		if d.IsDir() {
			w.old[d.Name()] = true
		}
	}
	return w, nil
}

func (w *exportWatch) scan() (exportProgress, error) {
	dirs, err := directories(w.root)
	if err != nil {
		return exportProgress{}, err
	}
	var result exportProgress
	var selected string
	for _, d := range dirs {
		name := d.Name()
		if !d.IsDir() || w.old[name] || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		id, base := "", ""
		if strings.HasPrefix(name, pendingPrefix) {
			id = strings.TrimPrefix(name, pendingPrefix)
		} else if m := exportName.FindStringSubmatch(name); m != nil {
			id = m[2]
			base = m[1] + "-" + m[3] + "-part"
		}
		if id == "" || w.old[pendingPrefix+id] || w.id != "" && id != w.id {
			continue
		}
		if selected != "" {
			return exportProgress{}, errors.New("同时发现多个新的导出目录，无法确认本轮归属")
		}
		selected = id
		result, err = inspectParts(filepath.Join(w.root, name), base)
		if err != nil {
			return exportProgress{}, err
		}
	}
	if selected != "" {
		w.id = selected
	}
	return result, nil
}

// During compression just stat each volume. After atomic publication check
// every central directory and reject missing, duplicate or empty parts.
func inspectParts(dir, base string) (exportProgress, error) {
	p := exportProgress{path: dir, final: base != ""}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return exportProgress{}, err
	}
	seen := map[int]bool{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return exportProgress{}, err
		}
		if !info.Mode().IsRegular() {
			return exportProgress{}, errors.New("分卷不是普通文件")
		}
		p.parts++
		p.bytes += info.Size()
		if !p.final {
			continue
		}
		digits := strings.TrimSuffix(strings.TrimPrefix(n, base), ".zip")
		index, parseErr := strconv.Atoi(digits)
		if !strings.HasPrefix(n, base) || !partNumber.MatchString(digits) || parseErr != nil || index < 1 || seen[index] {
			return exportProgress{}, fmt.Errorf("异常分卷名 %s", n)
		}
		seen[index] = true
		z, err := zip.OpenReader(filepath.Join(dir, n))
		if err != nil {
			return exportProgress{}, fmt.Errorf("读取分卷 %s 目录失败：%w", n, err)
		}
		count := len(z.File)
		z.Close()
		if count == 0 {
			return exportProgress{}, fmt.Errorf("空分卷 %s", n)
		}
	}
	if p.final && len(seen) == 0 {
		return exportProgress{}, errors.New("正式导出目录中没有 ZIP")
	}
	for i := 1; i <= len(seen); i++ {
		if !seen[i] {
			return exportProgress{}, fmt.Errorf("缺少分卷 %d", i)
		}
	}
	return p, nil
}
