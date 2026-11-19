package store

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// categoryOrderFile 记录同层子分类的展示顺序（JSON 数组，按目录名）。
const categoryOrderFile = ".category-order.json"

func readCategoryOrder(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, categoryOrderFile))
	if err != nil {
		return nil
	}
	var order []string
	if json.Unmarshal(raw, &order) != nil {
		return nil
	}
	return order
}

func writeCategoryOrder(dir string, names []string) error {
	raw, err := json.Marshal(names)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, categoryOrderFile), raw, 0o644)
}

// sortNodesByOrder 按清单顺序排列子分类，清单外的按名称升序。
func sortNodesByOrder(nodes []*Node, order []string) {
	rank := make(map[string]int, len(order))
	for i, name := range order {
		if _, ok := rank[name]; !ok {
			rank[name] = i
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		ri, oki := rank[nodes[i].Name]
		rj, okj := rank[nodes[j].Name]
		if oki && okj {
			return ri < rj
		}
		if oki != okj {
			return oki
		}
		return nodes[i].Name < nodes[j].Name
	})
}

// Node 是分类树节点（只包含目录）。Count 是相册分类内图片总数（含子分类）。
type Node struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Count    int     `json:"count"`
	Children []*Node `json:"children"`
}

func (s *Store) Tree(kind string) ([]*Node, error) {
	root, err := s.root(kind)
	if err != nil {
		return nil, err
	}
	nodes, _, err := walkTree(root, "")
	if err != nil {
		return nil, err
	}
	if nodes == nil {
		nodes = []*Node{}
	}
	// 附件目录不是文章文件夹
	if kind == KindNotes {
		filtered := make([]*Node, 0, len(nodes))
		for _, node := range nodes {
			if node.Name != noteAttachmentsDir {
				filtered = append(filtered, node)
			}
		}
		nodes = filtered
	}
	return nodes, nil
}

// walkTree 返回子目录节点，以及当前目录（含子目录）的图片总数。
func walkTree(dir, rel string) ([]*Node, int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	direct := 0
	var nodes []*Node
	for _, entry := range entries {
		if !entry.IsDir() {
			if allowedImageExt[strings.ToLower(filepath.Ext(entry.Name()))] {
				direct++
			}
			continue
		}
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		childRel := path.Join(rel, entry.Name())
		children, total, err := walkTree(filepath.Join(dir, entry.Name()), childRel)
		if err != nil {
			return nil, 0, err
		}
		if children == nil {
			children = []*Node{}
		}
		direct += total
		nodes = append(nodes, &Node{Name: entry.Name(), Path: childRel, Count: total, Children: children})
	}
	sortNodesByOrder(nodes, readCategoryOrder(dir))
	return nodes, direct, nil
}

// CreateCategory 在 parent 下创建一级分类。
func (s *Store) CreateCategory(kind, parent, name string) (*Node, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `/\`) {
		return nil, ErrInvalidPath
	}
	cleanName, err := SanitizeRel(name)
	if err != nil || strings.Contains(cleanName, "/") {
		return nil, ErrInvalidPath
	}

	parentDir, err := s.resolve(kind, parent)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(parentDir); err != nil || !info.IsDir() {
		return nil, ErrNotFound
	}

	rel := path.Join(parent, name)
	target, err := s.resolve(kind, rel)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(target); err == nil {
		return nil, ErrExists
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return nil, err
	}
	return &Node{Name: name, Path: rel, Children: []*Node{}}, nil
}

// RenameCategory 只改最后一级目录名；文章目录改名时会同步改写其中的标签。
func (s *Store) RenameCategory(kind, rel, newName string) (*Node, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" || strings.ContainsAny(newName, `<>:"|?*\`) {
		return nil, ErrInvalidPath
	}
	if clean, err := SanitizeRel(newName); err != nil || strings.Contains(clean, "/") {
		return nil, ErrInvalidPath
	}
	src, err := s.resolve(kind, rel)
	if err != nil {
		return nil, err
	}
	parent := path.Dir(rel)
	if parent == "." {
		parent = ""
	}
	newRel := path.Join(parent, newName)
	dst, err := s.resolve(kind, newRel)
	if err != nil {
		return nil, err
	}
	if stat, err := os.Stat(dst); err == nil {
		// 仅大小写不同时是同一个目录，继续改名而不是报冲突
		sameDir := false
		if cur, curErr := os.Stat(src); curErr == nil && os.SameFile(stat, cur) {
			sameDir = true
		}
		if !sameDir {
			return nil, ErrExists
		}
	}
	if err := os.Rename(src, dst); err != nil {
		return nil, err
	}
	if kind == KindNotes {
		if err := s.rewriteTags(dst, path.Base(rel), newName); err != nil {
			return nil, err
		}
		// 保留侧边栏里的排序位置
		s.renameFolderInOrder(path.Base(rel), newName)
	}
	// 同级分类的排序清单里也改名，位置不变
	if parentDir, err := s.resolve(kind, parent); err == nil {
		renameCategoryInOrder(parentDir, path.Base(rel), newName)
	}
	return &Node{Name: newName, Path: newRel, Children: []*Node{}}, nil
}

// ReorderCategories 保存同一父级下子分类的展示顺序；不存在或重复的目录名会被忽略。
func (s *Store) ReorderCategories(kind, parent string, order []string) error {
	dir, err := s.resolve(kind, parent)
	if err != nil {
		return err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ErrNotFound
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ErrNotFound
	}
	existing := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			existing[entry.Name()] = true
		}
	}
	clean := make([]string, 0, len(order))
	seen := make(map[string]bool, len(order))
	for _, name := range order {
		if existing[name] && !seen[name] {
			clean = append(clean, name)
			seen[name] = true
		}
	}
	return writeCategoryOrder(dir, clean)
}

func renameCategoryInOrder(dir, oldName, newName string) {
	order := readCategoryOrder(dir)
	if len(order) == 0 {
		return
	}
	changed := false
	for i, name := range order {
		if name == oldName {
			order[i] = newName
			changed = true
		}
	}
	if changed {
		_ = writeCategoryOrder(dir, order)
	}
}

func removeCategoryFromOrder(dir, name string) {
	order := readCategoryOrder(dir)
	if len(order) == 0 {
		return
	}
	clean := make([]string, 0, len(order))
	for _, item := range order {
		if item != name {
			clean = append(clean, item)
		}
	}
	if len(clean) != len(order) {
		_ = writeCategoryOrder(dir, clean)
	}
}

// rewriteTags 把目录内笔记的旧标签改成新标签，保证侧边栏标签和目录名一致。
func (s *Store) rewriteTags(dir, oldTag, newTag string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		rel, err := filepath.Rel(s.NotesDir, p)
		if err != nil {
			return err
		}
		note, err := s.GetNote(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		changed := false
		tags := append([]string(nil), note.Tags...)
		for i, tag := range tags {
			if tag == oldTag {
				tags[i] = newTag
				changed = true
			}
		}
		if !changed {
			return nil
		}
		base := strings.TrimSuffix(filepath.Base(p), ".md")
		return writeNote(p, NoteInput{Title: note.Title, Date: note.Date, Tags: tags, Content: note.Content}, base)
	})
}

// DeleteCategory 只能删除空目录；目录里还有图片/文章/子分类时返回 ErrNotEmpty。
func (s *Store) DeleteCategory(kind, rel string) error {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return ErrInvalidPath
	}
	// 文章附件目录是所有文章共用的资源，不允许当普通文件夹删除
	if kind == KindNotes && rel == noteAttachmentsDir {
		return ErrInvalidPath
	}
	target, err := s.resolve(kind, rel)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return ErrNotFound
	}
	if len(entries) > 0 {
		return ErrNotEmpty
	}
	if err := os.Remove(target); err != nil {
		return err
	}
	removeCategoryFromOrder(filepath.Dir(target), path.Base(rel))
	return nil
}
