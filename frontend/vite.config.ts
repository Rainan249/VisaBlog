import { defineConfig, loadEnv, type ViteDevServer } from "vite";
import vue from "@vitejs/plugin-vue";
import fs from "node:fs";
import path from "node:path";
import matter from "gray-matter";
import { buildPostSlug } from "./src/lib/slug.ts";
import { stripMarkdown } from "./src/lib/text.ts";
import { getQqMusicPayload } from "./api/qq-music.ts";
import { getCodetimePayload } from "./api/codetime.ts";

/** Obsidian 附件目录（相对 posts/），开发时由 /images 中间件读取，构建时复制到 dist/images */
const IMG_DIR = "Picture";
const POSTS_DIR = "posts";

interface ScannedPost {
  slug: string;
  title: string;
  date: string;
  tags: string[];
  /** 项目根相对路径，如 /posts/xxx.md —— 前端按它懒加载正文 */
  file: string;
  excerpt: string;
}

function normalizeTags(raw: unknown): string[] {
  if (Array.isArray(raw)) return raw.map(String);
  return raw ? [String(raw)] : [];
}

/**
 * 一次扫描 posts 目录，产出文章元数据。
 * 构建期就把 frontmatter 解析好：前端不再需要 gray-matter，也不再需要
 * 把全部 Markdown 正文打进首屏 chunk。
 */
function scanPosts(): ScannedPost[] {
  const postsRoot = path.join(process.cwd(), POSTS_DIR);
  const files: string[] = [];

  (function walk(dir: string) {
    const entries = fs
      .readdirSync(dir, { withFileTypes: true })
      .sort((a, b) => a.name.localeCompare(b.name));
    for (const entry of entries) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        if (entry.name !== ".obsidian") walk(full);
      } else if (entry.name.endsWith(".md")) {
        files.push(full);
      }
    }
  })(postsRoot);

  const usedSlugs = new Map<string, number>();

  const posts = files.map((full) => {
    const raw = fs.readFileSync(full, "utf-8");
    const { data, content } = matter(raw);
    const rel = path.relative(postsRoot, full).replace(/\\/g, "/");
    const tags = normalizeTags((data as { tags?: unknown }).tags);

    let slug = buildPostSlug(rel, tags);
    const seen = usedSlugs.get(slug);
    if (seen) {
      usedSlugs.set(slug, seen + 1);
      slug = `${slug}-${seen + 1}`;
    } else {
      usedSlugs.set(slug, 1);
    }

    const date = data.date
      ? data.date instanceof Date
        ? data.date.toISOString().split("T")[0]
        : String(data.date)
      : fs.statSync(full).mtime.toISOString().split("T")[0];

    return {
      slug,
      title: data.title || slug.split("/").pop() || slug,
      date,
      tags,
      file: `/${POSTS_DIR}/${rel}`,
      excerpt: stripMarkdown(content).slice(0, 200),
    };
  });

  return posts.sort(
    (a, b) => new Date(b.date).getTime() - new Date(a.date).getTime()
  );
}

function escapeXml(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

function buildRssXml(posts: ScannedPost[], siteUrl: string): string {
  const items = posts
    .slice(0, 20)
    .map(
      (p) => `    <item>
      <title>${escapeXml(p.title)}</title>
      <link>${siteUrl}/blog/${encodeURI(p.slug)}</link>
      <guid>${siteUrl}/blog/${encodeURI(p.slug)}</guid>
      <pubDate>${new Date(p.date).toUTCString()}</pubDate>
      <description>${escapeXml(p.excerpt)}</description>
    </item>`
    )
    .join("\n");

  return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>Rainan's ink</title>
    <link>${siteUrl}</link>
    <description>Recording the bits and pieces of life</description>
    <language>zh-CN</language>
    <atom:link href="${siteUrl}/rss.xml" rel="self" type="application/rss+xml"/>
${items}
  </channel>
</rss>`;
}

function buildSitemapXml(posts: ScannedPost[], siteUrl: string): string {
  const staticPaths = ["/", "/blog", "/gallery", "/about"];
  const entries = [
    ...staticPaths.map((p) => ({ loc: p, lastmod: "" })),
    ...posts.map((p) => ({
      loc: `/blog/${encodeURI(p.slug)}`,
      lastmod: p.date.split("T")[0],
    })),
  ];

  return `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${entries
  .map(
    (e) =>
      `  <url>\n    <loc>${siteUrl}${e.loc}</loc>${
        e.lastmod ? `\n    <lastmod>${e.lastmod}</lastmod>` : ""
      }\n  </url>`
  )
  .join("\n")}
</urlset>`;
}

function buildRobotsTxt(siteUrl: string): string {
  return `User-agent: *
Allow: /

Sitemap: ${siteUrl}/sitemap.xml
`;
}

/**
 * 开发环境把 /api/xxx 直接回 JSON。
 * 不加这个中间件，请求会落到 SPA fallback 拿到 HTML。
 */
function devJsonMiddleware(
  server: ViteDevServer,
  route: string,
  load: () => Promise<string | null>
) {
  server.middlewares.use(route, async (_req, res) => {
    const body = await load();
    res.setHeader("Cache-Control", "no-store");
    res.setHeader("Content-Type", "application/json; charset=utf-8");
    if (!body) {
      res.statusCode = 502;
      res.end(JSON.stringify({ error: `${route} unavailable` }));
      return;
    }
    res.statusCode = 200;
    res.end(body);
  });
}

/** 读取后台保存的文章文件夹顺序（拖拽排序时写入 posts/.folders-order.json） */
function readNoteFolderOrder(): string[] {
  try {
    const raw = JSON.parse(
      fs.readFileSync(path.join(process.cwd(), POSTS_DIR, ".folders-order.json"), "utf8")
    );
    return Array.isArray(raw) ? raw.map(String) : [];
  } catch {
    return [];
  }
}

/** 读取分类内的展示顺序清单（后台拖拽排序时写入） */
function readGalleryOrder(dir: string): Map<string, number> {
  try {
    const raw = JSON.parse(fs.readFileSync(path.join(dir, ".gallery-order.json"), "utf8"));
    if (!Array.isArray(raw)) return new Map();
    return new Map(raw.map((name, index) => [String(name), index]));
  } catch {
    return new Map();
  }
}

/** 读取同一目录下子分类的展示顺序（后台拖拽分类时写入） */
function readCategoryOrder(dir: string): Map<string, number> {
  try {
    const raw = JSON.parse(fs.readFileSync(path.join(dir, ".category-order.json"), "utf8"));
    if (!Array.isArray(raw)) return new Map();
    return new Map(raw.map((name, index) => [String(name), index]));
  } catch {
    return new Map();
  }
}

function sortCategoryNames(dir: string, names: string[]): string[] {
  const rank = readCategoryOrder(dir);
  return [...names].sort((a, b) => {
    const ra = rank.get(a);
    const rb = rank.get(b);
    if (ra !== undefined && rb !== undefined) return ra - rb;
    if (ra !== undefined) return -1;
    if (rb !== undefined) return 1;
    return a.localeCompare(b);
  });
}

function sortGalleryImages(dir: string, files: string[]): string[] {
  const rank = readGalleryOrder(dir);
  return [...files].sort((a, b) => {
    const ra = rank.get(a);
    const rb = rank.get(b);
    if (ra !== undefined && rb !== undefined) return ra - rb;
    if (ra !== undefined) return -1;
    if (rb !== undefined) return 1;
    return a.localeCompare(b);
  });
}

/** 扫描 public/gallery 目录，自动生成 gallery 数据 */
function scanGalleryData(): { name: string; subcategories: { name: string; images: string[] }[] }[] {
  const galleryDir = path.join(process.cwd(), "public", "gallery");
  if (!fs.existsSync(galleryDir)) return [];

  const IMAGE_EXTS = new Set([".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".bmp"]);
  const isImageFile = (file: string) => IMAGE_EXTS.has(path.extname(file).toLowerCase());

  const result: { name: string; subcategories: { name: string; images: string[] }[] }[] = [];

  const categoryNames = sortCategoryNames(
    galleryDir,
    fs
      .readdirSync(galleryDir, { withFileTypes: true })
      .filter((entry) => entry.isDirectory() && !entry.name.startsWith("."))
      .map((entry) => entry.name)
  );

  for (const categoryName of categoryNames) {
    const categoryPath = path.join(galleryDir, categoryName);
    const category = { name: categoryName, subcategories: [] as { name: string; images: string[] }[] };

    // 根目录的图片作为 name="" 的子分类
    const rootImages = sortGalleryImages(
      categoryPath,
      fs
        .readdirSync(categoryPath)
        .filter((f) => fs.statSync(path.join(categoryPath, f)).isFile() && isImageFile(f))
    );
    if (rootImages.length > 0) {
      category.subcategories.push({
        name: "",
        images: rootImages.map((f) => `/gallery/${categoryName}/${f}`),
      });
    }

    const subNames = sortCategoryNames(
      categoryPath,
      fs
        .readdirSync(categoryPath, { withFileTypes: true })
        .filter((entry) => entry.isDirectory() && !entry.name.startsWith("."))
        .map((entry) => entry.name)
    );

    for (const subName of subNames) {
      const subPath = path.join(categoryPath, subName);
      const images = sortGalleryImages(
        subPath,
        fs
          .readdirSync(subPath)
          .filter((f) => fs.statSync(path.join(subPath, f)).isFile() && isImageFile(f))
      );

      if (images.length > 0) {
        category.subcategories.push({
          name: subName,
          images: images.map((f) => `/gallery/${categoryName}/${subName}/${f}`),
        });
      }
    }

    if (category.subcategories.length > 0) result.push(category);
  }

  return result;
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const qqMusicKey = env.QQMUSIC_API_KEY || process.env.QQMUSIC_API_KEY || "";
  const siteUrl = (env.VITE_SITE_URL || process.env.VITE_SITE_URL || "").replace(/\/$/, "");

  return {
    plugins: [
      vue(),
      {
        name: "virtual-gallery-data",
        resolveId(id) {
          if (id === "virtual:gallery-data") return "\0" + id;
        },
        load(id) {
          if (id === "\0virtual:gallery-data") {
            return `export default ${JSON.stringify(scanGalleryData())}`;
          }
        },
        configureServer(server) {
          // 后台上传/删除图片后让相册数据失效并刷新
          server.watcher.add(path.join(process.cwd(), "public", "gallery"));
          const refresh = (file: string) => {
            const isImage = /\.(png|jpe?g|gif|svg|webp|bmp|avif)$/i.test(file);
            const isManifest = [".gallery-order.json", ".category-order.json"].includes(
              path.basename(file)
            );
            if (!isImage && !isManifest) return;
            const mod = server.moduleGraph.getModuleById("\0virtual:gallery-data");
            if (mod) server.moduleGraph.invalidateModule(mod);
            // 只通知相册页刷新，不做整页 full-reload：后台上传/拖拽时会把自己的页面刷掉
            server.ws.send({ type: "custom", event: "gallery:update", data: {} });
          };
          server.watcher.on("add", refresh);
          server.watcher.on("unlink", refresh);
          server.watcher.on("change", refresh);
        },
      },
      {
        name: "virtual-post-meta",
        resolveId(id) {
          if (id === "virtual:post-meta") return "\0" + id;
        },
        load(id) {
          if (id === "\0virtual:post-meta") {
            const meta = scanPosts().map(({ excerpt: _excerpt, ...rest }) => rest);
            return `export default ${JSON.stringify(meta)}`;
          }
        },
        configureServer(server) {
          // 增删改 Markdown 后让虚拟模块失效，并通知前台刷新；后台自己处理列表，不做整页刷新
          server.watcher.add(path.join(process.cwd(), POSTS_DIR));
          const refresh = (file: string) => {
            if (!file.endsWith(".md")) return;
            const mod = server.moduleGraph.getModuleById("\0virtual:post-meta");
            if (mod) server.moduleGraph.invalidateModule(mod);
            server.ws.send({ type: "custom", event: "post:update", data: {} });
          };
          server.watcher.on("add", refresh);
          server.watcher.on("unlink", refresh);
          server.watcher.on("change", refresh);
        },
      },
      {
        name: "virtual-folder-order",
        resolveId(id) {
          if (id === "virtual:folder-order") return "\0" + id;
        },
        load(id) {
          if (id === "\0virtual:folder-order") {
            return `export default ${JSON.stringify(readNoteFolderOrder())}`;
          }
        },
        configureServer(server) {
          // 后台调整文件夹顺序后让前台标签行跟着变
          server.watcher.add(path.join(process.cwd(), POSTS_DIR));
          const refresh = (file: string) => {
            if (path.basename(file) !== ".folders-order.json") return;
            const mod = server.moduleGraph.getModuleById("\0virtual:folder-order");
            if (mod) server.moduleGraph.invalidateModule(mod);
            // 后台拖动时不能整页刷掉后台，只让前台页面自己刷新
            server.ws.send({ type: "custom", event: "folder:update", data: {} });
          };
          server.watcher.on("add", refresh);
          server.watcher.on("unlink", refresh);
          server.watcher.on("change", refresh);
        },
      },
      {
        name: "qq-music-dev-api",
        configureServer(server) {
          // maxAgeMs = 0：每次都触发一次后台刷新，但请求立刻返回已有缓存
          devJsonMiddleware(server, "/api/qq-music", () => getQqMusicPayload(qqMusicKey, 0));
        },
      },
      {
        name: "codetime-dev-api",
        configureServer(server) {
          devJsonMiddleware(server, "/api/codetime", getCodetimePayload);
        },
      },
      {
        name: "serve-posts-images",
        configureServer(server) {
          server.middlewares.use("/images", (req, res, next) => {
            const decodedUrl = decodeURIComponent(req.url || "");
            const filePath = path.join(process.cwd(), POSTS_DIR, IMG_DIR, decodedUrl);
            if (fs.existsSync(filePath) && fs.statSync(filePath).isFile()) {
              const ext = path.extname(filePath).toLowerCase();
              const mimeMap: Record<string, string> = {
                ".png": "image/png",
                ".jpg": "image/jpeg",
                ".jpeg": "image/jpeg",
                ".gif": "image/gif",
                ".svg": "image/svg+xml",
                ".webp": "image/webp",
              };
              res.setHeader("Content-Type", mimeMap[ext] || "application/octet-stream");
              res.setHeader("Cache-Control", "max-age=3600");
              res.end(fs.readFileSync(filePath));
            } else {
              next();
            }
          });
        },
        closeBundle() {
          const srcDir = path.join(process.cwd(), POSTS_DIR, IMG_DIR);
          const destDir = path.join(process.cwd(), "dist", "images");
          if (fs.existsSync(srcDir)) {
            fs.mkdirSync(destDir, { recursive: true });
            for (const file of fs.readdirSync(srcDir)) {
              const srcFile = path.join(srcDir, file);
              if (fs.statSync(srcFile).isFile()) {
                fs.copyFileSync(srcFile, path.join(destDir, file));
              }
            }
          }
          if (siteUrl) {
            const posts = scanPosts();
            fs.writeFileSync(path.join(process.cwd(), "dist", "rss.xml"), buildRssXml(posts, siteUrl));
            fs.writeFileSync(path.join(process.cwd(), "dist", "sitemap.xml"), buildSitemapXml(posts, siteUrl));
            fs.writeFileSync(path.join(process.cwd(), "dist", "robots.txt"), buildRobotsTxt(siteUrl));
          }
        },
      },
    ],
    server: {
      // 后台 API 走本地 Go 服务；/api/qq-music、/api/codetime 由上面的插件中间件优先处理
      proxy: {
        "/api": {
          target: "http://127.0.0.1:8080",
          changeOrigin: true,
        },
      },
    },
  };
});
