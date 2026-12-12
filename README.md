# Santatree 克隆版 🎄

[mmigu.com](https://mmigu.com)「一起装点一棵圣诞树」的完整复刻：种下你的圣诞树 →
生成分享链接 → 朋友打开链接，把照片和悄悄话挂到树上。

## 功能

- 首页：星空飘雪、轻触点亮圣诞树、背景音乐（WebAudio 合成《铃儿响叮当》，无音频文件）
- 种树：填名字即生成 `/t/<8位ID>` 分享链接，无需注册登录
- 挂装饰：照片 + 昵称 + 留言必填（和原站一致），照片变成树上的装饰球，点开看
- 留言可见性三选一：**悄悄话**（只有树的主人能看，默认）/ **留到圣诞**
  （12 月 25 日 0 点解锁，之前谁都看不到）/ **公开**
- 分享面板：复制链接 / 复制邀请文案；主人另有「保存钥匙」链接，换设备打开即恢复主人身份
- 主人管理：摘下任意装饰、删除整棵树
- ✨ 散开/收拢装饰球、怎么玩说明、移动端适配
- 防护：照片前端压缩去 EXIF + 服务端魔数校验、按 IP 限流
  （种树 20/时、挂装饰 60/时）、每棵树最多 300 个装饰

## 部署到 Vercel（推荐）

架构：静态前端 + Serverless Functions（`api/`）+ Upstash Redis（数据）+ Vercel Blob（照片）。
Vercel 函数文件系统不持久，所以数据和照片必须走这两个托管存储（都有免费额度）。

1. 在 Vercel 里 **Add New → Project**，导入本仓库，框架预设选 **Other**，
   其余保持默认（`vercel.json` 已配好构建与 `/t/:id` 路由），先 Deploy 一次。
2. 打开项目 **Storage** 页：
   - **Create Database → Blob**，Access 选 **Public**，连接到本项目
     （自动注入 `BLOB_READ_WRITE_TOKEN`）；
   - **Marketplace → Upstash → Redis**，建一个免费库并连接到本项目
     （自动注入 `KV_REST_API_URL` / `KV_REST_API_TOKEN`）。
3. **Redeploy** 一次让环境变量生效。打开 `https://<你的域名>/healthz`，
   返回 `storageReady: true` 即配置完成。
4. （可选）Settings → Domains 绑自己的域名。

注意：Vercel 函数请求体上限约 4.5MB，照片在浏览器端已压缩到最长边 1280px，
正常照片远低于上限；服务端另设 4MB 拦截。

## 自托管部署（Docker / Go 二进制）

同一套前端另有一份零依赖 Go 实现（`main.go`），数据落本地 `data/` 目录：

```bash
docker compose up -d --build     # 只绑 127.0.0.1:8080，前面挂反代做 HTTPS
# 或
go build -o santatree . && PORT=8080 DATA_DIR=./data ./santatree
```

反代示例（Nginx/OpenResty）：

```nginx
server {
    listen 443 ssl;
    server_name tree.example.com;
    client_max_body_size 10m;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

Go 版环境变量：`PORT`（默认 8080）、`DATA_DIR`（默认 `./data`）、
`TRUST_PROXY=1`（经反代时限流按真实 IP 算）。备份 = 打包整个 `data/`
（`db.json` + `uploads/`），恢复 = 把 `DATA_DIR` 指回备份目录。

两套实现 API 与数据语义一致，但存储不互通，选一套部署即可。

## 已知取舍

- 无账号体系：主人身份靠浏览器 localStorage 里的 token + 「保存钥匙」链接恢复，
  钥匙链接泄露等于主人权限泄露，不要发给别人。
- 树是 2D 分层绘制 + 彩灯，原站是 3D 粒子旋转树；原站的「圣诞小票」「手势玩」
  未复刻。音乐是合成旋律，不是原站音频。页面文案与流程按原站对齐，代码为独立实现。

## 开发

```bash
npm install && npm test     # Vercel API（内存存储跑全流程）
go test ./... && go vet ./...   # Go 版
```

前端源码只有一份：`web/index.html`。Vercel 构建时由 `vercel.json` 的
`buildCommand` 拷到 `public/`；Go 版直接 embed 它。
