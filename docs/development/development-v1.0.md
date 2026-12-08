# 开发文档 v1.0

> **状态**：生效（v1.0）。  
> **读者**：要本地开发、跑测试、提 PR 的人。  
> **读完能做**：按版本要求搭环境、验证工具链、避开 Windows 临时目录坑。  
> **最后校验**：2026-12-08

---

## 1. 环境要求

| 项 | 要求 | 实测/说明 |
| --- | --- | --- |
| Node.js | ≥ 20 | `v24.20.0` |
| npm | ≥ 10 | `11.19.0` |
| Go | 1.27 | `go1.27.4 windows/amd64` |
| Git | ≥ 2.40 | `2.55.0.windows.3` |
| Docker | W4 才需要 | 当前未安装 |
| OS | Windows 11 / Linux | Windows 11，PowerShell 5.1 |

说明：

- Go 版本必须与 `src/server/go.mod` 的 `go 1.27` 一致；低于该版本会报 `go.mod requires go >= 1.27`。
- Docker 只在 W4（T1-T4 部署验收）需要，本地开发不依赖。

## 2. 安装依赖与验证

### 2.1 前端

```powershell
cd src/web
npm ci          # 按 package-lock.json 安装，CI 也用它
npm run build   # vue-tsc --noEmit && vite build
npm run dev     # http://localhost:5173；/api 代理到 127.0.0.1:8080
```

- registry 默认 `https://registry.npmjs.org/`；网络超时可临时换镜像（`npm config set registry ...`），但不要提交到仓库配置。
- `src/web` 首次安装依赖需要网络。

### 2.2 后端

```powershell
cd src/server
go mod download
go test ./...
```

- 当前没有第三方依赖，`go mod download` 很快；后续引入依赖时，GOPROXY 可按网络情况临时设置（如 `https://goproxy.cn,direct`），不写进仓库。
- Go 版本必须与 `go.mod` 的 `go 1.27` 一致。

### 2.3 CI

C0-T4 会用固定的 Node/Go 版本重跑上述命令；CI 建立后以 CI 结果为准，本文档的“实测”列只代表当前开发机。

## 3. Windows：esbuild 临时目录坑

**现象**

```text
[vite:esbuild-transpile] remove C:\Users\<user>\AppData\Local\Temp\esbuild-<hash>: Access is denied.
```

**原因**：esbuild 把大块产物写到 `%TEMP%` 再删除，部分 Windows 环境（安全软件、临时目录策略）拒绝删除。不是代码或版本问题；Linux/CI 不会出现。

**处理**：把 `TMP`/`TEMP` 指到项目内已被 git 忽略的目录：

```powershell
$env:TMP  = "$PWD\node_modules\.cache\tmp"
$env:TEMP = $env:TMP
npm run build
```

需要长期生效就写进用户环境变量（`setx TMP ...`），或在每条构建命令前临时设置。

## 4. 后续

- 目录说明、编码约定、提交与 PR 流程：随 W0 补齐（v1.1）；
- 部署与运维步骤见 [../deployment/](../deployment/)、[../runbook/](../runbook/)。
