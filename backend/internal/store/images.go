package store

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var allowedImageExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".svg": true, ".bmp": true, ".avif": true,
}

type Image struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	URL     string    `json:"url"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// galleryOrderFile 记录分类内图片的展示顺序（JSON 数组，按文件名）。
const galleryOrderFile = ".gallery-order.json"

func readImageOrder(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, galleryOrderFile))
	if err != nil {
		return nil
	}
	var order []string
	if json.Unmarshal(raw, &order) != nil {
		return nil
	}
	return order
}

func writeImageOrder(dir string, names []string) error {
	raw, err := json.Marshal(names)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, galleryOrderFile), raw, 0o644)
}

// listImageNames 返回目录内所有图片文件名，按名称升序。
func listImageNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !allowedImageExt[strings.ToLower(filepath.Ext(entry.Name()))] {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

// mergeOrder 保留清单中仍存在的顺序，把清单外的新图片按名称追加到末尾。
func mergeOrder(order, existing []string) []string {
	present := make(map[string]bool, len(existing))
	for _, name := range existing {
		present[name] = true
	}
	seen := make(map[string]bool, len(existing))
	merged := make([]string, 0, len(existing))
	for _, name := range order {
		if present[name] && !seen[name] {
			merged = append(merged, name)
			seen[name] = true
		}
	}
	for _, name := range existing {
		if !seen[name] {
			merged = append(merged, name)
			seen[name] = true
		}
	}
	return merged
}

// sortImageNames 按清单顺序排序，清单外按名称升序。
func sortImageNames(names []string, order []string) {
	rank := make(map[string]int, len(order))
	for i, name := range order {
		if _, ok := rank[name]; !ok {
			rank[name] = i
		}
	}
	sort.SliceStable(names, func(i, j int) bool {
		ri, iok := rank[names[i]]
		rj, jok := rank[names[j]]
		switch {
		case iok && jok:
			return ri < rj
		case iok:
			return true
		case jok:
			return false
		default:
			return names[i] < names[j]
		}
	})
}

func appendImageOrder(dir string, names []string) error {
	merged := mergeOrder(readImageOrder(dir), listImageNames(dir))
	added := make(map[string]bool, len(names))
	for _, name := range names {
		added[name] = true
	}
	out := make([]string, 0, len(merged)+len(names))
	for _, name := range merged {
		if !added[name] {
			out = append(out, name)
		}
	}
	for _, name := range names {
		out = append(out, name)
	}
	return writeImageOrder(dir, out)
}

func syncImageOrder(dir string) error {
	return writeImageOrder(dir, mergeOrder(readImageOrder(dir), listImageNames(dir)))
}

// cleanupImageOrder 同步顺序清单；图片删光后移除清单，避免目录删不掉。
func cleanupImageOrder(dir string) {
	if len(listImageNames(dir)) == 0 {
		_ = os.Remove(filepath.Join(dir, galleryOrderFile))
		return
	}
	_ = syncImageOrder(dir)
}

func (s *Store) ListImages(category string) ([]Image, error) {
	dir, err := s.resolve(KindImages, category)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(dir); err != nil {
		return nil, ErrNotFound
	}

	names := listImageNames(dir)
	sortImageNames(names, readImageOrder(dir))

	images := make([]Image, 0, len(names))
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		rel := path.Join(category, name)
		images = append(images, Image{
			Name:    name,
			Path:    rel,
			URL:     mediaURL(rel),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	return images, nil
}

func (s *Store) SaveImages(category string, files []*multipart.FileHeader) ([]Image, error) {
	dir, err := s.resolve(KindImages, category)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, ErrNotFound
	}

	saved := make([]Image, 0, len(files))
	for _, header := range files {
		name, err := safeAttachmentName(header.Filename)
		if err != nil {
			return saved, err
		}
		src, err := header.Open()
		if err != nil {
			return saved, err
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(src, head)
		if !looksLikeImage(head[:n]) {
			src.Close()
			return saved, errors.New("只允许上传图片：" + name)
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			src.Close()
			return saved, err
		}

		finalName := uniqueName(dir, name)
		full := filepath.Join(dir, finalName)
		dst, err := os.Create(full)
		if err != nil {
			src.Close()
			return saved, err
		}
		if _, err := io.Copy(dst, src); err != nil {
			dst.Close()
			src.Close()
			return saved, err
		}
		dst.Close()
		src.Close()

		info, _ := os.Stat(full)
		rel := path.Join(category, finalName)
		img := Image{Name: finalName, Path: rel, URL: mediaURL(rel), ModTime: time.Now()}
		if info != nil {
			img.Size = info.Size()
			img.ModTime = info.ModTime()
		}
		saved = append(saved, img)
	}
	if len(saved) > 0 {
		names := make([]string, len(saved))
		for i, img := range saved {
			names[i] = img.Name
		}
		if err := appendImageOrder(dir, names); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

func (s *Store) DeleteImage(rel string) error {
	full, err := s.resolve(KindImages, rel)
	if err != nil {
		return err
	}
	if !allowedImageExt[strings.ToLower(filepath.Ext(full))] {
		return ErrInvalidPath
	}
	if err := os.Remove(full); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	cleanupImageOrder(filepath.Dir(full))
	return nil
}

// ReorderImages 保存分类内图片的展示顺序；清单外的图片按名称追加在末尾。
func (s *Store) ReorderImages(category string, order []string) error {
	dir, err := s.resolve(KindImages, category)
	if err != nil {
		return err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ErrNotFound
	}

	existing := listImageNames(dir)
	present := make(map[string]bool, len(existing))
	for _, name := range existing {
		present[name] = true
	}
	seen := make(map[string]bool, len(existing))
	final := make([]string, 0, len(existing))
	for _, name := range order {
		if present[name] && !seen[name] {
			final = append(final, name)
			seen[name] = true
		}
	}
	for _, name := range existing {
		if !seen[name] {
			final = append(final, name)
		}
	}
	return writeImageOrder(dir, final)
}

// MoveImage 把图片移动到另一个分类，保持原文件名（同名时追加序号）。
func (s *Store) MoveImage(rel, category string) (Image, error) {
	src, err := s.resolve(KindImages, rel)
	if err != nil {
		return Image{}, err
	}
	if !allowedImageExt[strings.ToLower(filepath.Ext(src))] {
		return Image{}, ErrInvalidPath
	}
	info, err := os.Stat(src)
	if err != nil || info.IsDir() {
		return Image{}, ErrNotFound
	}

	destDir, err := s.resolve(KindImages, category)
	if err != nil {
		return Image{}, err
	}
	if destInfo, err := os.Stat(destDir); err != nil || !destInfo.IsDir() {
		return Image{}, ErrNotFound
	}

	name := filepath.Base(src)
	if filepath.Clean(filepath.Dir(src)) != filepath.Clean(destDir) {
		name = uniqueName(destDir, name)
		if err := os.Rename(src, filepath.Join(destDir, name)); err != nil {
			return Image{}, err
		}
		cleanupImageOrder(filepath.Dir(src))
		_ = appendImageOrder(destDir, []string{name})
	}

	relDest := path.Join(category, name)
	if stat, err := os.Stat(filepath.Join(destDir, name)); err == nil {
		info = stat
	}
	return Image{
		Name:    name,
		Path:    relDest,
		URL:     mediaURL(relDest),
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}, nil
}

func mediaURL(rel string) string {
	u := url.URL{Path: "/gallery/" + rel}
	return u.EscapedPath()
}

// noteAttachmentsDir 是 Obsidian 附件目录（相对 posts/），文章按文件名引用其中的图片。
const noteAttachmentsDir = "Picture"

// SaveNoteImages 把正文引用的图片保存到 posts/Picture，保留原文件名。
// 同名文件视为已存在并跳过，避免重复上传生成 -1 副本导致 ![[文件名]] 失效。
func (s *Store) SaveNoteImages(files []*multipart.FileHeader) (saved, skipped []string, err error) {
	dir := filepath.Join(s.NotesDir, noteAttachmentsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	saved = make([]string, 0, len(files))
	skipped = make([]string, 0)

	for _, header := range files {
		name, err := safeAttachmentName(header.Filename)
		if err != nil {
			return saved, skipped, err
		}
		full := filepath.Join(dir, name)
		if _, statErr := os.Stat(full); statErr == nil {
			skipped = append(skipped, name)
			continue
		}

		src, err := header.Open()
		if err != nil {
			return saved, skipped, err
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(src, head)
		if !looksLikeImage(head[:n]) {
			src.Close()
			return saved, skipped, errors.New("只允许上传图片：" + name)
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			src.Close()
			return saved, skipped, err
		}

		dst, err := os.Create(full)
		if err != nil {
			src.Close()
			return saved, skipped, err
		}
		if _, err := io.Copy(dst, src); err != nil {
			dst.Close()
			src.Close()
			return saved, skipped, err
		}
		dst.Close()
		src.Close()
		saved = append(saved, name)
	}
	return saved, skipped, nil
}

// safeAttachmentName 保留 Obsidian 原文件名（空格、大小写、中文），只做安全校验。
func safeAttachmentName(name string) (string, error) {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == ".." {
		return "", ErrInvalidPath
	}
	if strings.ContainsAny(name, `<>:"|?*`+"\x00") || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return "", ErrInvalidPath
	}
	if isReservedWindowsName(name) {
		return "", ErrInvalidPath
	}
	ext := strings.ToLower(filepath.Ext(name))
	if !allowedImageExt[ext] {
		return "", errors.New("不支持的图片格式：" + ext)
	}
	return name, nil
}

func uniqueName(dir, name string) string {
	candidate := name
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, candidate)); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
		candidate = base + "-" + strconv.Itoa(i) + ext
	}
}

func looksLikeImage(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	ct := http.DetectContentType(head)
	return strings.HasPrefix(ct, "image/") || strings.Contains(ct, "xml")
}
