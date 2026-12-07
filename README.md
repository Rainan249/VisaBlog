# VisaBlog

个人博客：Vue 3 前端 + Go 后台服务。

```
VisaBlog/
├─ frontend/   Vue 3 + TypeScript + Vite 站点（含 /admin 管理页）
└─ backend/   Go 单用户后台：登录、笔记按标签管理、图片分类上传
```

## 一键启动（推荐）

Windows 下双击 `scripts/dev.cmd`，或在 PowerShell 里：

```powershell
.\scripts\dev.ps1
```

脚本会自动：

1. 检查 Node.js
2. 检测 Go，没有则下载便携版到 `.tools/`（只下一次）
3. 首次运行时生成 `backend/.env`（随机后台密码）
4. 编译并启动 Go 后端、启动 Vite
5. 打开 `http://localhost:5173/admin`

其他参数：

```powershell
.\scripts\dev.ps1 -NoBrowser     # 不自动开浏览器
.\scripts\dev.ps1 -SmokeTest     # 启动→检查→自动停止（用于验证环境）
.\scripts\dev.ps1 -GoExe "C:\Program Files\Go\bin\go.exe"   # 指定 Go
```

日志在 `.run/`，按 `Ctrl+C` 会同时停止前后端。

## 手动启动

```bash
# 终端 1：后端
cd backend
cp .env.example .env          # 改账号密码
go run ./cmd/server           # http://localhost:8080

# 终端 2：前端
cd frontend
npm install
npm run dev                   # http://localhost:5173
```

- 站点：<http://localhost:5173/>
- 后台：<http://localhost:5173/admin>

Vite 会把 `/api` 代理到 `http://127.0.0.1:8080`。

## 当前测试模式

`backend/.env` 里现在设了：

```
AUTH_DISABLED=true
```

后台 `/admin` 直接进入、不需要登录；前台 `/feedback` 可提交意见，后台「意见」页查看。上线前把 `AUTH_DISABLED` 改回 `false`。

> 修改 `backend/.env` 后必须重启后端才会生效（脚本里按 `Ctrl+C` 再重跑即可）。

## 内容如何存放

| 内容 | 位置 |
| --- | --- |
| 笔记 Markdown | `frontend/posts/<首个标签>/<文件名>.md` |
| 笔记内嵌图片 | `frontend/posts/Picture/`（构建时输出到 `/images/`） |
| 后台上传图片 / 相册图片 | `frontend/public/gallery/<大类>/<子类>/` |

笔记目录按 frontmatter 的第一个标签组织（没有标签的放 `未分类/`），文件名就是文章标题；文章的 URL 分类同样取第一个标签，因此移动目录不会改变链接。后台仍按标签归类浏览，不展示目录树；新建文章从左侧文件夹的「+」进入并预填该文件夹标签，新建或修改笔记时目录由第一个标签自动决定，改标签会把文件一并移动；文章行右侧的「⋯」菜单里点「删除文章」后还要再确认一次才真正删除。左侧文件夹可以拖动排序，顺序记录在 `posts/.folders-order.json`（没有该文件时按文章数排序）；前台博客页的标签行按同一顺序展示，文章列表本身仍按日期倒序。后台编辑器可直接粘贴 Obsidian 导出的 Markdown，「上传图片 / 上传文件夹」会把附件保存到 `posts/Picture` 并保留原文件名。后台「图片」直接管理相册的 `public/gallery` 分类，可上传单张、多张或整个文件夹，相册页展示的就是同一批图片；拖拽卡片可调整展示顺序，拖到左侧分类可换位置（顺序记录在各分类的 `.gallery-order.json`，不重命名文件）；左侧分类可在同层拖动排序（记录在该目录的 `.category-order.json`，相册页同步生效），分类行右侧「⋯」负责新建子分类、重命名和删除，卡片右上角「⋯」里的删除同样需要二次确认。

## 部署

- 前端是 Vite 静态产物，可部署到 OpenResty/Nginx；Go 后端提供 `/api/admin/*`、`/api/feedback`、`/api/qq-music` 和 `/api/codetime`。
- 同源部署时把 `/api/` 全部反向代理到 Go（默认 `127.0.0.1:8080`），前端 `VITE_API_BASE` 留空；`QQMUSIC_API_KEY` 配在 Go 进程环境。
- 前端目录只保留静态构建产物，不再包含 Serverless 函数或平台部署配置。
- 后台上传后如需更新线上静态站，需要重新构建前端（这是当前静态架构的约束，后续可改成构建钩子或运行时内容 API）。

详细说明见 [`frontend/README.md`](frontend/README.md) 和 [`backend/README.md`](backend/README.md)。
