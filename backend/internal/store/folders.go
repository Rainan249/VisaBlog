package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// noteFolderOrderFile 记录后台文章侧边栏文件夹的展示顺序（JSON 数组，按目录名）。
const noteFolderOrderFile = ".folders-order.json"

// NoteFolderOrder 返回文章文件夹的自定义顺序；没有清单时返回空数组。
func (s *Store) NoteFolderOrder() ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(s.NotesDir, noteFolderOrderFile))
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	var order []string
	if err := json.Unmarshal(raw, &order); err != nil {
		return []string{}, nil
	}
	if order == nil {
		order = []string{}
	}
	return order, nil
}

// ReorderNoteFolders 保存文章文件夹的展示顺序；不存在或重复的目录名会被忽略。
func (s *Store) ReorderNoteFolders(order []string) error {
	return s.saveNoteFolderOrder(order)
}

// saveNoteFolderOrder 只写入当前真实存在的文章目录，避免清单里留下垃圾数据。
func (s *Store) saveNoteFolderOrder(order []string) error {
	entries, err := os.ReadDir(s.NotesDir)
	if err != nil {
		return err
	}
	existing := make(map[string]bool, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() && !strings.HasPrefix(name, ".") && name != noteAttachmentsDir {
			existing[name] = true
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
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.NotesDir, noteFolderOrderFile), raw, 0o644)
}

// renameFolderInOrder 让文件夹改名后仍保留原来的排序位置。
func (s *Store) renameFolderInOrder(oldName, newName string) {
	order, err := s.NoteFolderOrder()
	if err != nil || len(order) == 0 {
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
		_ = s.saveNoteFolderOrder(order)
	}
}
