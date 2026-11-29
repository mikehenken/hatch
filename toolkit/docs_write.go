package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

func listHubDocs(p Paths) []Doc {
	out := listDocs(docsRoot(p))
	e := LoadEngine(p)
	inst := e.Installed()
	for id, m := range e.Modules {
		if _, ok := inst[id]; !ok {
			continue
		}
		for _, d := range listDocs(filepath.Join(m.Dir, "docs")) {
			d.Path = "module/" + id + "/" + d.Path
			d.Group = id
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func searchHubDocs(p Paths, q string, limit int) []Hit {
	q = strings.ToLower(strings.TrimSpace(q))
	if len(q) < 2 {
		return nil
	}
	var out []Hit
	for _, d := range listHubDocs(p) {
		abs, err := docAbs(p, d.Path)
		if err != nil {
			continue
		}
		f, err := os.Open(abs)
		if err != nil {
			continue
		}
		hits := scanDocHits(f, d, q, 2, limit-len(out))
		f.Close()
		out = append(out, hits...)
		if len(out) >= limit {
			break
		}
	}
	return out
}

var slugOK = regexp.MustCompile(`[^a-z0-9]+`)

func slugTitle(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = slugOK.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "note"
	}
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	return s
}

func validGroup(group string) error {
	if group == "" || group == "." || strings.Contains(group, "/") || strings.Contains(group, "..") {
		return fmt.Errorf("group must be a single folder name")
	}
	for _, r := range group {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("group must be a single folder name")
	}
	return nil
}

// CreateDoc writes a new Markdown file under the hub. Group is one folder.
func CreateDoc(p Paths, title, group, body, by string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || strings.ContainsAny(title, "/\\\n") {
		return "", fmt.Errorf("title is required")
	}
	group = strings.Trim(strings.TrimSpace(group), "/")
	if group == "" {
		group = "notes"
	}
	if err := validGroup(group); err != nil {
		return "", err
	}
	rel := group + "/" + slugTitle(title) + ".md"
	if _, err := cleanDoc(rel); err != nil {
		return "", err
	}
	root := docsRoot(p)
	abs := filepath.Join(root, rel)
	if _, err := os.Stat(abs); err == nil {
		return "", fmt.Errorf("%s already exists", rel)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	text := body
	if strings.TrimSpace(text) == "" {
		text = fmt.Sprintf("---\ntitle: %q\ndescription: \"\"\n---\n\n# %s\n", title, title)
	}
	if err := os.WriteFile(abs, []byte(text), 0o644); err != nil {
		return "", err
	}
	Journal(p, by, "doc.create", rel, title, true)
	return rel, nil
}

// ExportDoc copies a document's raw Markdown into the hub export folder.
func ExportDoc(p Paths, rel string) (string, string, error) {
	md, err := openDoc(p, rel)
	if err != nil {
		return "", "", err
	}
	name := filepath.Base(rel)
	dir := filepath.Join(docsRoot(p), "export")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	saved := filepath.Join(dir, name)
	if err := os.WriteFile(saved, []byte(md), 0o644); err != nil {
		return "", "", err
	}
	return saved, md, nil
}
