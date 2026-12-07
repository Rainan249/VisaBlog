# VisaBlog Backend

Go 编写的单用户后台服务，为前端 `/admin` 页面提供：

- 登录（bcrypt + JWT，HttpOnly Cookie）
- 笔记按标签浏览与 Markdown CRUD（目录由首个标签决定）
- 相册图片的分类树、单张/文件夹上传与删除（直接写 `public/gallery`）
- 文件系统即存储，不依赖数据库

## 运行

需要 Go 1.26+。

```bash
cd backend
cp .env.example .env      # 修改账号密码与 SESSION_SECRET
go run ./cmd/server       # 监听 :8080
```

前端另开一个终端：

```bash
cd frontend
npm run dev               # http://localhost:5173/admin
```

Vite 已把 `/api` 代理到 `http://localhost:8080`。

QQ 音乐报告代理读取 `QQMUSIC_API_KEY`（见 `.env.example`）。密钥只存在于 Go 进程环境，不会进入前端构建；留空时 `/api/qq-music` 返回 502 JSON。CodeTime 代理不需要密钥，内存缓存 20 分钟。

## 目录约定

| 内容 | 默认目录 | 说明 |
| --- | --- | --- |
| 笔记 | `../frontend/posts/<首个标签>/<slug>.md` | 直接进入站点内容目录，构建时自动收录 |
| 图片 | `../frontend/public/gallery/<分类路径>/` | 与相册页共用同一批图片，构建时自动打包 |

笔记目录按 frontmatter 的第一个标签组织（无标签放 `未分类/`）：新建时目录不存在会自动创建，修改标签时文件会跟着移动；后台按标签浏览时递归扫描全部目录。图片分类就是目录层级，任意深度，后台「图片」页与相册页使用同一批文件。每个分类目录下的 `.gallery-order.json` 记录展示顺序（不重命名文件），后台拖拽排序或跨分类移动图片时自动维护，删光图片后清单会一并移除。

## API 一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/qq-music` | 公开。QQ 音乐月度听歌报告代理（含封面补全，内存缓存 10 分钟）；未配置密钥或上游失败返回 502 JSON |
| GET | `/api/codetime` | 公开。CodeTime 编程总时长代理；内存缓存 20 分钟，上游失败时回退旧数据 |
| POST | `/api/admin/login` | `{username,password}` |
| POST | `/api/admin/logout` | 退出 |
| GET | `/api/admin/me` | 当前登录用户 |
| GET | `/api/admin/tree?kind=notes\|images` | 分类树（图片节点带 `count`，含子分类图片总数；文章树不含 `Picture` 附件目录） |
| POST | `/api/admin/categories` | `{kind,parent,name}` |
| PATCH | `/api/admin/categories` | `{kind,path,name}`；文章目录改名会同步改写其中的标签 |
| DELETE | `/api/admin/categories?kind=&path=` | 只能删除空目录，目录非空返回 409（`posts/Picture` 除外） |
| GET | `/api/admin/notes?category=` | 指定目录的笔记列表 |
| GET | `/api/admin/notes/all` | 全部笔记（含标签，后台按标签浏览） |
| GET | `/api/admin/note?path=` | 笔记详情 |
| POST | `/api/admin/notes` | `{title,date,tags,content}` 新建笔记（文件名=标题，目录取首个标签） |
| PUT | `/api/admin/note?path=` | 更新笔记（标题变或首个标签变时自动改名/移动） |
| DELETE | `/api/admin/note?path=` | 删除笔记 |
| GET | `/api/admin/images?category=` | 图片列表（按 `.gallery-order.json` 排序） |
| POST | `/api/admin/images?category=` | multipart `files` 多图上传 |
| PUT | `/api/admin/images/order` | `{category,order:[文件名]}`，保存拖拽后的展示顺序 |
| PATCH | `/api/admin/image` | `{path,category}`，把图片移动到另一个分类 |
| POST | `/api/admin/note-images` | multipart `files`，文章内嵌图片存到 `posts/Picture`（保留原文件名） |
| DELETE | `/api/admin/image?path=` | 删除图片 |
| POST | `/api/feedback` | 公开接口，提交意见反馈 |
| GET | `/api/admin/feedback` | 意见列表 |
| DELETE | `/api/admin/feedback?id=` | 删除意见 |

## 测试期免登录

开发/演示阶段可以在 `.env` 里设置：

```
AUTH_DISABLED=true
```

此时所有 `/api/admin/*` 接口跳过 JWT 校验，后台直接进入（页面会显示「测试模式」。**上线前务必改回 `false`。**

## 意见反馈

- 前台页面：`/feedback`，无需登录即可提交
- 后台「意见」页：查看/删除
- 存储：`FEEDBACK_DIR`（默认 `backend/data/feedback/*.json`）
- 同一 IP 10 秒内只能提交一次

## 生产部署提醒

原型默认直接写前端目录，适合「后端与前端在同一台机器/同一份 checkout」的部署方式。
如果后端要独立部署，请把 `NOTES_DIR` / `IMAGES_DIR` 指向持久化目录，并另行处理发布构建与反向代理。
