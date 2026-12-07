# Rainan's ink

个人博客站点：Vue 3 + TypeScript + Vite，内容直接来自 Obsidian 笔记库（`posts/`）。

## 快速开始

```bash
npm install
npm run dev        # http://localhost:5173
npm run build      # 类型检查 + 生产构建到 dist/
npm run preview    # 本地预览构建产物
npm run typecheck  # 只跑 vue-tsc
```

## 后台管理（/admin）

管理页由 `src/views/Admin.vue` 提供，数据来自同仓库的 Go 后端（`../backend`）：

- 登录：单用户，bcrypt + JWT HttpOnly Cookie
- 笔记：按标签浏览 + Markdown 编辑/预览，按首个标签写入 `posts/<标签>/<标题>.md`，标签从已有标签下拉选择；可直接粘贴 Obsidian 导出的 Markdown；新建文章只能从左侧文件夹行右侧的「+」进入（自动预填该文件夹标签）；每个文件夹右侧的「⋯」菜单可重命名或删除 `posts/<标签>/` 目录（只能删空目录，重命名会同步改写文章标签）；「全部」右侧的「⋯」可新建空目录，空目录也会显示在侧边栏并可被选为标签；文章列表里每篇文章右侧的「⋯」菜单展开「删除文章」，点击后需再点一次「确认删除」才真正删除；文章可拖到左侧任意文件夹完成移动（改首个标签），左侧文件夹本身也可拖动排序（顺序保存在 `posts/.folders-order.json`，博客页标签行通过 `virtual:folder-order` 读取同一顺序，文章列表仍按日期倒序）
- 内嵌图片：编辑器内「上传图片 / 上传文件夹」统一保存到 `posts/Picture`（保留原文件名），正文用 `![[文件名]]` 引用
- 图片：大类/子类分类树 + 单张/多张/文件夹上传，直接写入 `public/gallery/`（相册页共用）；左侧分类可在同层拖动排序（顺序保存在该目录的 `.category-order.json`，相册页同样生效），分类行右侧「⋯」可新建子分类 / 重命名 / 删除（只能删空分类）；卡片可拖拽调整顺序，也可拖到左侧分类完成移动，卡片右上角「⋯」里的「删除图片」需再确认一次才真正删除

本地开发时 Vite 已把 `/api` 代理到 `http://127.0.0.1:8080`。
若前后端分开部署，设置 `VITE_API_BASE` 指向后端地址。

环境变量（复制 `.env.example` 为 `.env`）：

| 变量 | 说明 |
| --- | --- |
| `VITE_SITE_URL` | 线上域名。配置后构建时才会生成 `rss.xml` / `sitemap.xml` / `robots.txt` |
| `VITE_WALINE_SERVER` | Waline 评论服务地址；不配则不显示评论区 |

QQ 音乐密钥已迁移到 Go 后端：配置 `backend/.env` 的 `QQMUSIC_API_KEY`，不再使用前端环境变量。

## 目录结构

```
src/
├─ views/        页面：Home / Blog / Post / Gallery / Tag / About / NotFound
├─ components/   通用组件：导航、时间轴、目录树、光标特效等
├─ lib/          纯逻辑：文章元数据、Markdown 渲染、主题、文本工具
├─ router/       路由（按页懒加载）
└─ style.css     全局设计变量与 Markdown 样式
posts/           Obsidian 笔记（Markdown + 附件）
public/gallery/  相册图片，构建时自动扫描
```

## 内容约定

- 目录按首个标签组织：`posts/<tags[0]>/<标题>.md`，无标签的笔记放 `未分类/`。
- `posts/` 下任意层级的 `.md` 都会被收录，`.obsidian/` 自动忽略；目录层级不影响 URL。
- frontmatter 支持 `title`、`date`、`tags`；`tags[0]` 同时作为文章 URL 的分类前缀。
- 文件名就是文章标题：后台新建或修改标题时会同步改名，标签只能从已有标签里选择。
- 图片用 Obsidian 的 `![[xxx.png]]` 写法即可，构建时会映射到 `/images/`。

## 实现要点

- **文章元数据在构建期解析**（`vite.config.ts` 的 `virtual:post-meta`），正文按需分块加载，首页不会下载全部笔记。
- **路由级代码分割**：每个页面单独打包。
- **Markdown**：`marked` + 自定义渲染器，支持 Obsidian Callout、GitHub 仓库卡片、代码块复制、链接预览、KaTeX。
- **代码高亮**：`highlight.js` 只注册文章里实际用到的语言（见 `src/lib/highlight.ts`）。

## 部署

静态产物部署到任意 Web 服务器；同源部署时把 `/api/` 全部反向代理到 Go 后端（默认 `127.0.0.1:8080`）。QQ 音乐与 CodeTime 均已由 Go 提供，不再需要 Serverless 函数。
