package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Note struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Title   string   `json:"title"`
	Date    string   `json:"date"`
	Tags    []string `json:"tags"`
	Content string   `json:"content,omitempty"`
}

type NoteInput struct {
	Title   string   `json:"title"`
	Date    string   `json:"date"`
	Tags    []string `json:"tags"`
	Content string   `json:"content"`
}

type frontMatter struct {
	Title string   `yaml:"title"`
	Date  string   `yaml:"date"`
	Tags  []string `yaml:"tags,omitempty"`
}

func (s *Store) ListNotes(category string) ([]Note, error) {
	dir, err := s.resolve(KindNotes, category)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ErrNotFound
	}
	notes := make([]Note, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		rel := path.Join(category, entry.Name())
		note, err := s.GetNote(rel)
		if err != nil {
			continue
		}
		note.Content = ""
		notes = append(notes, note)
	}
	sort.Slice(notes, func(i, j int) bool {
		if notes[i].Date != notes[j].Date {
			return notes[i].Date > notes[j].Date
		}
		return notes[i].Name > notes[j].Name
	})
	return notes, nil
}

// ListAllNotes 递归扫描全部笔记，不区分目录（后台按标签浏览）。
func (s *Store) ListAllNotes() ([]Note, error) {
	notes := make([]Note, 0)
	err := filepath.WalkDir(s.NotesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != s.NotesDir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		rel, err := filepath.Rel(s.NotesDir, p)
		if err != nil {
			return err
		}
		note, err := s.GetNote(filepath.ToSlash(rel))
		if err != nil {
			return nil // 单个文件解析失败不影响整棵列表
		}
		note.Content = ""
		notes = append(notes, note)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(notes, func(i, j int) bool {
		if notes[i].Date != notes[j].Date {
			return notes[i].Date > notes[j].Date
		}
		return notes[i].Name > notes[j].Name
	})
	return notes, nil
}

func (s *Store) GetNote(rel string) (Note, error) {
	full, err := s.resolve(KindNotes, rel)
	if err != nil {
		return Note{}, err
	}
	if !strings.HasSuffix(strings.ToLower(full), ".md") {
		return Note{}, ErrInvalidPath
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return Note{}, ErrNotFound
	}
	fm, body, err := parseFrontMatter(string(raw))
	if err != nil {
		return Note{}, err
	}
	name := strings.TrimSuffix(path.Base(rel), ".md")
	if fm.Title == "" {
		fm.Title = name
	}
	if fm.Date == "" {
		if info, statErr := os.Stat(full); statErr == nil {
			fm.Date = info.ModTime().Format("2006-01-02")
		}
	}
	tags := fm.Tags
	if tags == nil {
		tags = []string{} // 序列化成 []，避免前端拿到 null
	}
	return Note{
		Path:    rel,
		Name:    name,
		Title:   fm.Title,
		Date:    fm.Date,
		Tags:    tags,
		Content: body,
	}, nil
}

// noteDir 决定笔记存放目录：frontmatter 的第一个标签，无标签归入「未分类」。
func noteDir(tags []string) string {
	if len(tags) == 0 {
		return "未分类"
	}
	name := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', '<', '>', ':', '"', '|', '?', '*', 0:
			return ' '
		}
		if r < 0x20 {
			return ' '
		}
		return r
	}, strings.TrimSpace(tags[0]))
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, ". ")
	if name == "" || isReservedWindowsName(name) {
		return "未分类"
	}
	return name
}

// noteFileName 把标题转成文件名（不含 .md），只去掉文件系统不支持的字符，
// 保留空格、大小写和中文，保证「标题就是文件名」。
func noteFileName(title string) string {
	title = strings.TrimSuffix(strings.TrimSpace(title), ".md")
	name := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', '<', '>', ':', '"', '|', '?', '*', 0:
			return ' '
		}
		if r < 0x20 {
			return ' '
		}
		return r
	}, title)
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, ". ")
	if name == "" || isReservedWindowsName(name) {
		return ""
	}
	return name
}

func (s *Store) CreateNote(in NoteInput) (Note, error) {
	category := noteDir(in.Tags)
	dir, err := s.resolve(KindNotes, category)
	if err != nil {
		return Note{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Note{}, err
	}

	base := noteFileName(in.Title)
	if base == "" {
		base = "untitled-" + time.Now().Format("20060102-150405")
	}
	rel := path.Join(category, base+".md")
	full, err := s.resolve(KindNotes, rel)
	if err != nil {
		return Note{}, err
	}
	if _, err := os.Stat(full); err == nil {
		return Note{}, ErrExists
	}
	if err := writeNote(full, in, base); err != nil {
		return Note{}, err
	}
	return s.GetNote(rel)
}

func (s *Store) UpdateNote(rel string, in NoteInput) (Note, error) {
	full, err := s.resolve(KindNotes, rel)
	if err != nil {
		return Note{}, err
	}
	if !strings.HasSuffix(strings.ToLower(full), ".md") {
		return Note{}, ErrInvalidPath
	}
	if _, err := os.Stat(full); err != nil {
		return Note{}, ErrNotFound
	}
	base := strings.TrimSuffix(path.Base(rel), ".md")
	// 标题即文件名：标题变了要跟着改名；标签变了要跟着换目录
	newBase := noteFileName(in.Title)
	if newBase == "" {
		newBase = base
	}

	targetRel := path.Join(noteDir(in.Tags), newBase+".md")
	if targetRel != rel {
		targetFull, err := s.resolve(KindNotes, targetRel)
		if err != nil {
			return Note{}, err
		}
		// 目标存在且不是同一个文件时报冲突（Windows 大小写不敏感需要 SameFile 判断）
		sameFile := false
		if stat, err := os.Stat(targetFull); err == nil {
			if cur, curErr := os.Stat(full); curErr == nil && os.SameFile(stat, cur) {
				sameFile = true
			} else {
				return Note{}, ErrExists
			}
		}
		if err := os.MkdirAll(filepath.Dir(targetFull), 0o755); err != nil {
			return Note{}, err
		}
		// 仅大小写不同时先改名，避免在大小写不敏感的磁盘上写坏或误删
		if sameFile {
			if err := os.Rename(full, targetFull); err != nil {
				return Note{}, err
			}
		}
		if err := writeNote(targetFull, in, newBase); err != nil {
			return Note{}, err
		}
		if !sameFile {
			if err := os.Remove(full); err != nil {
				return Note{}, err
			}
		}
		return s.GetNote(targetRel)
	}

	if err := writeNote(full, in, newBase); err != nil {
		return Note{}, err
	}
	return s.GetNote(rel)
}

func (s *Store) DeleteNote(rel string) error {
	full, err := s.resolve(KindNotes, rel)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(full), ".md") {
		return ErrInvalidPath
	}
	if err := os.Remove(full); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func writeNote(full string, in NoteInput, fallbackName string) error {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fallbackName
	}
	date := strings.TrimSpace(in.Date)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	tags := make([]string, 0, len(in.Tags))
	for _, tag := range in.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	fm := frontMatter{Title: title, Date: date, Tags: tags}
	head, err := yaml.Marshal(fm)
	if err != nil {
		return err
	}

	body := strings.TrimLeft(strings.ReplaceAll(in.Content, "\r\n", "\n"), "\n")
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}

	var b strings.Builder
	b.WriteString("---\n")
	b.Write(head)
	b.WriteString("---\n\n")
	b.WriteString(body)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, []byte(b.String()), 0o644)
}

func parseFrontMatter(raw string) (frontMatter, string, error) {
	var fm frontMatter
	raw = strings.TrimPrefix(raw, "\ufeff")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return fm, raw, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return fm, raw, nil
	}
	body := strings.Join(lines[end+1:], "\n")
	body = strings.TrimPrefix(body, "\n")

	var data map[string]any
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &data); err != nil {
		return fm, body, err
	}
	fm.Title = asString(data["title"])
	fm.Date = asString(data["date"])
	fm.Tags = asStringSlice(data["tags"])
	return fm, body, nil
}

func asString(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(value)
	case time.Time:
		return value.Format("2006-01-02")
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
}

func asStringSlice(v any) []string {
	var out []string
	switch value := v.(type) {
	case nil:
		return nil
	case []string:
		return value
	case []any:
		for _, item := range value {
			if s := asString(item); s != "" {
				out = append(out, s)
			}
		}
	case string:
		for _, part := range strings.Split(value, ",") {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
