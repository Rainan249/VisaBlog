package store

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeRel(t *testing.T) {
	valid := []string{"", "学习笔记", "学习笔记/Go", "02 - areas/学业发展/code"}
	for _, input := range valid {
		if _, err := SanitizeRel(input); err != nil {
			t.Fatalf("SanitizeRel(%q) 应通过，实际错误: %v", input, err)
		}
	}

	invalid := []string{"..", "../etc", "a/../../b", "/etc/passwd", "a/b?c", `a\..\b`, "CON", "a/ /b"}
	for _, input := range invalid {
		if _, err := SanitizeRel(input); err == nil {
			t.Fatalf("SanitizeRel(%q) 应被拒绝", input)
		}
	}
}

func TestNoteRoundTrip(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCategory(KindNotes, "", "学习笔记"); err != nil {
		t.Fatal(err)
	}
	created, err := st.CreateNote(NoteInput{
		Title:   "Go 入门",
		Date:    "2026-11-18",
		Tags:    []string{"学习笔记", "Go"},
		Content: "# 标题\n\n正文内容。",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 标题就是文件名（保留空格和中文）
	if created.Path != "学习笔记/Go 入门.md" {
		t.Fatalf("路径不符合预期: %s", created.Path)
	}

	got, err := st.GetNote(created.Path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Go 入门" || len(got.Tags) != 2 {
		t.Fatalf("元数据解析错误: %+v", got)
	}
	if got.Content != "# 标题\n\n正文内容。\n" {
		t.Fatalf("正文解析错误: %q", got.Content)
	}

	updated, err := st.UpdateNote(created.Path, NoteInput{Title: "Go 入门（改）", Tags: []string{"学习笔记", "Go"}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Go 入门（改）" || updated.Path != "学习笔记/Go 入门（改）.md" {
		t.Fatalf("改标题后文件名应跟着变: %+v", updated)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "学习笔记", "Go 入门.md")); !os.IsNotExist(err) {
		t.Fatal("改名后旧文件应被删除")
	}

	if err := st.DeleteNote(updated.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "学习笔记", "Go 入门（改）.md")); !os.IsNotExist(err) {
		t.Fatal("删除后文件仍存在")
	}
}

func TestTreeChildrenNeverNil(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCategory(KindNotes, "", "一级"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCategory(KindNotes, "一级", "二级"); err != nil {
		t.Fatal(err)
	}
	tree, err := st.Tree(KindNotes)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].Children == nil || len(tree[0].Children) != 1 {
		t.Fatalf("树结构错误: %+v", tree)
	}
	if tree[0].Children[0].Children == nil {
		t.Fatal("叶子节点 Children 不能是 nil（前端会渲染失败）")
	}
}

func TestListAllNotes(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	// 目录由首个标签决定，A 落在 学习笔记/
	if _, err := st.CreateNote(NoteInput{
		Title: "A", Date: "2026-09-01", Tags: []string{"学习笔记"},
	}); err != nil {
		t.Fatal(err)
	}
	// 手工写入嵌套目录的笔记，验证递归扫描
	nestedDir := filepath.Join(root, "notes", "学习笔记", "嵌套")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDir, "b.md"), []byte("---\ntitle: B\ndate: 2026-09-02\ntags: [Go]\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 无标签的 C 归入 未分类/
	if _, err := st.CreateNote(NoteInput{
		Title: "C", Date: "2026-09-03",
	}); err != nil {
		t.Fatal(err)
	}
	// 隐藏目录（如 .obsidian）里的笔记应被忽略
	hidden := filepath.Join(root, "notes", ".obsidian")
	if err := os.MkdirAll(hidden, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hidden, "x.md"), []byte("---\ntitle: X\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	notes, err := st.ListAllNotes()
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 3 {
		t.Fatalf("应返回 3 篇笔记，实际 %d: %+v", len(notes), notes)
	}
	if notes[0].Title != "C" || notes[1].Title != "B" || notes[2].Title != "A" {
		t.Fatalf("应按日期倒序: %+v", notes)
	}
	if notes[1].Path != "学习笔记/嵌套/b.md" {
		t.Fatalf("路径应为相对 posts 根的斜杠路径: %s", notes[1].Path)
	}
	if notes[1].Content != "" {
		t.Fatal("列表结果不应包含正文")
	}
	if notes[0].Tags == nil || len(notes[0].Tags) != 0 {
		t.Fatalf("无标签笔记的 Tags 应为空数组而不是 nil: %#v", notes[0].Tags)
	}
	if notes[0].Path != "未分类/C.md" {
		t.Fatalf("无标签笔记应归入 未分类/: %s", notes[0].Path)
	}
}

func TestRenameNoteFolderSyncsTags(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNote(NoteInput{
		Title: "文章", Date: "2026-01-01", Tags: []string{"旧标签", "其他"},
	}); err != nil {
		t.Fatal(err)
	}

	node, err := st.RenameCategory(KindNotes, "旧标签", "新标签")
	if err != nil {
		t.Fatal(err)
	}
	if node.Path != "新标签" {
		t.Fatalf("改名结果错误: %+v", node)
	}
	got, err := st.GetNote("新标签/文章.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "新标签" || got.Tags[1] != "其他" {
		t.Fatalf("标签应同步改名: %+v", got.Tags)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "旧标签")); !os.IsNotExist(err) {
		t.Fatal("旧目录应不存在")
	}
}

func TestDeleteEmptyCategoryOnly(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNote(NoteInput{
		Title: "A", Date: "2026-01-01", Tags: []string{"临时目录"},
	}); err != nil {
		t.Fatal(err)
	}

	// 非空目录拒绝删除，里面的文章不能被连带删掉
	if err := st.DeleteCategory(KindNotes, "临时目录"); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("非空目录应返回 ErrNotEmpty，实际: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "临时目录", "A.md")); err != nil {
		t.Fatal("拒绝删除时文章应保留")
	}
	// 清空后可以删除
	if err := st.DeleteNote("临时目录/A.md"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCategory(KindNotes, "临时目录"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "临时目录")); !os.IsNotExist(err) {
		t.Fatal("空目录删除后仍存在")
	}

	// 文章附件目录不允许删除
	picture := filepath.Join(root, "notes", "Picture")
	if err := os.MkdirAll(picture, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCategory(KindNotes, "Picture"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Picture 目录应拒绝删除，实际: %v", err)
	}
	// 附件目录不应出现在文章文件夹树里
	tree, err := st.Tree(KindNotes)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range tree {
		if node.Name == "Picture" {
			t.Fatal("文章文件夹树不应包含 Picture")
		}
	}

	// 图片分类非空同样拒绝，清空后才能删
	if _, err := st.CreateCategory(KindImages, "", "整删"); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(root, "images", "整删", "x.png")
	if err := os.WriteFile(img, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCategory(KindImages, "整删"); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("非空图片分类应返回 ErrNotEmpty，实际: %v", err)
	}
	if err := os.Remove(img); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCategory(KindImages, "整删"); err != nil {
		t.Fatal(err)
	}
}

func TestNoteDirectoryFollowsTags(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}

	// 标签目录不存在时自动创建
	created, err := st.CreateNote(NoteInput{
		Title: "第一篇", Date: "2026-01-01", Tags: []string{"新标签", "其他"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Path != "新标签/第一篇.md" {
		t.Fatalf("应按首个标签保存: %s", created.Path)
	}

	// 改标签后文件跟着移动到新目录
	moved, err := st.UpdateNote(created.Path, NoteInput{
		Title: "第一篇", Date: "2026-01-01", Tags: []string{"另一个"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Path != "另一个/第一篇.md" {
		t.Fatalf("改标签后应移动到新目录: %s", moved.Path)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "新标签", "第一篇.md")); !os.IsNotExist(err) {
		t.Fatal("旧目录的文件应被删除")
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "另一个", "第一篇.md")); err != nil {
		t.Fatal("新目录的文件应存在")
	}
}

func TestNoteFolderOrder(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"甲", "乙", "丙"} {
		if _, err := st.CreateCategory(KindNotes, "", name); err != nil {
			t.Fatal(err)
		}
	}

	// 不存在和重复的目录名会被忽略
	if err := st.ReorderNoteFolders([]string{"丙", "不存在", "甲", "丙"}); err != nil {
		t.Fatal(err)
	}
	order, err := st.NoteFolderOrder()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "丙,甲" {
		t.Fatalf("顺序未按清单保存: %v", order)
	}

	// 文件夹改名后保留排序位置
	if _, err := st.RenameCategory(KindNotes, "丙", "丁"); err != nil {
		t.Fatal(err)
	}
	order, _ = st.NoteFolderOrder()
	if strings.Join(order, ",") != "丁,甲" {
		t.Fatalf("改名后顺序应保留: %v", order)
	}
}

func TestCategoryOrder(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"甲", "乙", "丙"} {
		if _, err := st.CreateCategory(KindImages, "", name); err != nil {
			t.Fatal(err)
		}
	}
	names := func(nodes []*Node) string {
		out := make([]string, len(nodes))
		for i, node := range nodes {
			out[i] = node.Name
		}
		return strings.Join(out, ",")
	}

	// 不存在和重复的名称会被忽略
	if err := st.ReorderCategories(KindImages, "", []string{"丙", "不存在", "甲", "丙"}); err != nil {
		t.Fatal(err)
	}
	tree, err := st.Tree(KindImages)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(tree); got != "丙,甲,乙" {
		t.Fatalf("分类顺序未生效: %s", got)
	}

	// 改名后保留位置
	if _, err := st.RenameCategory(KindImages, "丙", "丁"); err != nil {
		t.Fatal(err)
	}
	tree, _ = st.Tree(KindImages)
	if got := names(tree); got != "丁,甲,乙" {
		t.Fatalf("改名后顺序应保留: %s", got)
	}

	// 删除后从清单里移除
	if err := st.DeleteCategory(KindImages, "甲"); err != nil {
		t.Fatal(err)
	}
	tree, _ = st.Tree(KindImages)
	if got := names(tree); got != "丁,乙" {
		t.Fatalf("删除后顺序错误: %s", got)
	}

	// 子分类同样按清单排序
	for _, name := range []string{"一", "二"} {
		if _, err := st.CreateCategory(KindImages, "丁", name); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReorderCategories(KindImages, "丁", []string{"二", "一"}); err != nil {
		t.Fatal(err)
	}
	tree, _ = st.Tree(KindImages)
	if got := names(tree[0].Children); got != "二,一" {
		t.Fatalf("子分类顺序未生效: %s", got)
	}
}

func TestGalleryReorderAndMove(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCategory(KindImages, "", "记录"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCategory(KindImages, "记录", "A"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCategory(KindImages, "记录", "B"); err != nil {
		t.Fatal(err)
	}
	dirA := filepath.Join(root, "images", "记录", "A")
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		if err := os.WriteFile(filepath.Join(dirA, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	names := func(images []Image) []string {
		out := make([]string, len(images))
		for i, img := range images {
			out[i] = img.Name
		}
		return out
	}

	images, err := st.ListImages("记录/A")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(images), ","); got != "a.png,b.png,c.png" {
		t.Fatalf("默认应按名称升序: %s", got)
	}

	if err := st.ReorderImages("记录/A", []string{"c.png", "不存在.png", "a.png", "b.png"}); err != nil {
		t.Fatal(err)
	}
	images, _ = st.ListImages("记录/A")
	if got := strings.Join(names(images), ","); got != "c.png,a.png,b.png" {
		t.Fatalf("排序未生效: %s", got)
	}

	moved, err := st.MoveImage("记录/A/a.png", "记录/B")
	if err != nil {
		t.Fatal(err)
	}
	if moved.Path != "记录/B/a.png" || moved.URL != "/gallery/%E8%AE%B0%E5%BD%95/B/a.png" {
		t.Fatalf("移动结果错误: %+v", moved)
	}
	images, _ = st.ListImages("记录/A")
	if got := strings.Join(names(images), ","); got != "c.png,b.png" {
		t.Fatalf("源目录顺序未同步: %s", got)
	}
	images, _ = st.ListImages("记录/B")
	if got := strings.Join(names(images), ","); got != "a.png" {
		t.Fatalf("目标目录缺少图片: %s", got)
	}

	// 分类树带图片数量（含子分类）
	tree, err := st.Tree(KindImages)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].Count != 3 {
		t.Fatalf("一级分类数量错误: %+v", tree)
	}
	counts := map[string]int{}
	for _, child := range tree[0].Children {
		counts[child.Name] = child.Count
	}
	if counts["A"] != 2 || counts["B"] != 1 {
		t.Fatalf("子分类数量错误: %+v", counts)
	}
}

func TestSaveNoteImagesPreservesNames(t *testing.T) {
	root := t.TempDir()
	st, err := New(filepath.Join(root, "notes"), filepath.Join(root, "images"), filepath.Join(root, "feedback"))
	if err != nil {
		t.Fatal(err)
	}

	makeFiles := func(name string) []*multipart.FileHeader {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, err := mw.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(part, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		form, err := multipart.NewReader(&buf, mw.Boundary()).ReadForm(1 << 20)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { form.RemoveAll() })
		return form.File["files"]
	}

	name := "Pasted image 20260101.png"
	saved, skipped, err := st.SaveNoteImages(makeFiles(name))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0] != name || len(skipped) != 0 {
		t.Fatalf("应保留原文件名: saved=%v skipped=%v", saved, skipped)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "Picture", name)); err != nil {
		t.Fatalf("图片应保存到 posts/Picture: %v", err)
	}

	// 同名文件再次上传应跳过，避免 ![[文件名]] 指向 -1 副本
	saved, skipped, err = st.SaveNoteImages(makeFiles(name))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 0 || len(skipped) != 1 || skipped[0] != name {
		t.Fatalf("同名文件应跳过: saved=%v skipped=%v", saved, skipped)
	}
}

func TestSafeAttachmentName(t *testing.T) {
	if name, err := safeAttachmentName("../../evil.png"); err != nil || name != "evil.png" {
		t.Fatalf("应降级为文件名本身: %q %v", name, err)
	}
	if name, err := safeAttachmentName("Pasted image 2026 (1).PNG"); err != nil || name != "Pasted image 2026 (1).PNG" {
		t.Fatalf("应保留原文件名: %q %v", name, err)
	}
	if _, err := safeAttachmentName("shell.exe"); err == nil {
		t.Fatal("非图片扩展名应被拒绝")
	}
	if _, err := safeAttachmentName("bad?.png"); err == nil {
		t.Fatal("非法字符应被拒绝")
	}
}
