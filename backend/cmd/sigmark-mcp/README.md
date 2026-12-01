# sigmark-mcp：把 SigMark 的只读接口交给智能体

独立进程 + stdio + JSON-RPC 2.0。它只做三件事：发现工具、裁剪结果、转发请求。
不实现任何判定——判定只有后端那一份实现。

## 为什么是独立进程，而不是给后端加一个 `/mcp` 路由

MCP 客户端（各类 agent 运行时、桌面客户端）的约定是**拉起一个子进程**，用一行一条
JSON-RPC 消息的 stdin/stdout 说话。stdio 不开端口、不新增鉴权面，进程随对话退出，
天然「本地、只读、用完即走」。

## 为什么走 HTTP 而不是 import 后端代码

`backend/cmd/sigmark` 是 `package main`，Go 不允许 import main 包。把内部函数复制一份过来，
判定链一改两边就不一致。HTTP 是唯一「一份实现、两套入口」的形态。

## 启动

MCP 客户端拉起它时，需要两个环境变量：

| 变量 | 值 |
| --- | --- |
| `SIGMARK_API_BASE` | 后端地址，例如 `http://192.168.1.114:48272` |
| `SIGMARK_ADMIN_TOKEN` | 后端 `backend/.env` 里的 `ADMIN_TOKEN`（不是 `REPOSITORY_READ_TOKEN`，那个只能读公开端口） |

```json
{
  "mcpServers": {
    "sigmark": {
      "command": "D:\\SigMark\\backend\\sigmark-mcp.exe",
      "env": {
        "SIGMARK_API_BASE": "http://192.168.1.114:48272",
        "SIGMARK_ADMIN_TOKEN": "<ADMIN_TOKEN>"
      }
    }
  }
}
```

手动试一句：

```powershell
'{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | .\sigmark-mcp.exe
```

stdout 只有协议消息；日志与诊断一律走 stderr——多一行文字就会让客户端解析失败。

## 工具

| 工具 | 参数 | 回答什么问题 |
| --- | --- | --- |
| `rom_review` | `report_id` 或 `report_json`，`baseline=auto\|model\|soc\|all`，`verbose` | 这一版 ROM 有没有把硬件面改坏 |
| `asset_drift` | `asset_id`，`verbose` | 这台机器一直是同一台吗 |
| `core_families` | `min_reports`，`verbose` | 这批机器有没有共用一套硬件身份 |
| `field_coverage` | `verbose` | 这条结论有没有依据（基线里有没有人提供这一维） |
| `evidence_verify` | `package_json`，`public_key_base64` | 这份证据包是不是我们签的、有没有被动过 |

`evidence_verify` 是**纯离线**的：不联网、不读库、不需要令牌。测试用「假 API 命中计数必须为 0」
钉住这一点，而不是只在注释里声明。

## 裁剪规则（默认开）

模型读的是返回文本，不是网页。后端为浏览器返回的逐通道全量里，绝大多数是「这一维没问题」。

- `checks` 默认只保留 `severity != info`（即 `high` 与 `low`），并给出 `checksTotal` / `checksOmitted` / `severityCounts`
- 单个字符串截断到 120 个字符（按 rune 切，不会切出半个汉字），截断处标 `…（已截断）`
- 数组超过 12 项时保留前 12 项并标注总数
- `verbose=true` 取全量

实测（线上 `e81b58de`，声明 sm8550、实测 Tensor G1 核集）：

```
后端全量 8780 字符 → MCP 裁剪后 4599 字符
verdict=suspicious  checksTotal=13  omitted=11  counts={"high":1,"low":1,"info":11}
保留：cpu.cpuParts(high)、system.buildId(low)
```

**被压掉的通道不是「不存在」，而是一个计数**——这一点必须出现在结果里，否则模型会把
「只有一条高风险」误读成「只检查了一条」。

## 错误文案

三条规矩：说清发生了什么、说清下一步做什么、绝不回显后端原始响应体。

- 缺令牌 → `missing_token`，告诉你去 `backend/.env` 取 `ADMIN_TOKEN`
- 401/403 → 区分「令牌错」与「用了只读令牌」
- 429 → 自动退避重试 4 次（150ms→300ms→600ms）；仍失败则提示「管理端限流 6 rps / 突发 20，降并发」
- 404 → 提示先列 reports / device-assets 拿 id，不要凭记忆拼 id

## 测试

```
cd D:\SigMark\backend
go test -count=1 ./cmd/sigmark-mcp/
```

12 个用例：协议协商、工具清单、未知工具、裁剪与计数、429 退避、401 文案、缺令牌、
rune 安全截断、离线验签（合法 / 篡改一位 / 换公钥）、进程内 JSON-RPC 往返。
