// SigMark MCP server：把后端已有的只读接口包装成智能体可以直接发现和调用的工具。
//
// 为什么是**独立进程 + stdio**，而不是给后端加一个 /mcp 路由：
//   - MCP 客户端（各类 agent 运行时、桌面客户端）按约定拉起一个子进程，用一行一条
//     JSON-RPC 2.0 的 stdin/stdout 说话。stdio 不需要开端口、不需要额外鉴权面，
//     进程随对话退出，天然「本地、只读、用完即走」。
//   - 后端的管理端 API 已经有鉴权、限流和判定链；MCP 只做「发现 + 裁剪 + 转发」，
//     不在这个进程里重新实现任何判定，避免同一问题出现两个答案。
//
// 为什么通过 HTTP 调同机 API，而不是 import 后端代码：
//   backend/cmd/sigmark 是 package main，Go 不允许 import main 包；把内部函数复制一份
//   到这里，判定链一改两边就不一致。HTTP 是唯一「一份实现、两套入口」的形态。
//
// 输出纪律：stdout 只放协议消息（任何一行多余文字都会让客户端解析失败），
// 日志、诊断、panic 之外的提示一律走 stderr。这一点在 serve 里用独立的 logger 强制。
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"
)

const (
	// mcpProtocolVersion 是默认协商结果。MCP 的 stdio 传输与 JSON-RPC 2.0 骨架
	// 在这几版之间没有破坏性变化；把支持的版本列出来、客户端要哪版给哪版，
	// 比只认一个版本更容易接进现成的客户端。
	mcpProtocolVersion = "2025-06-18"

	mcpServerName    = "sigmark-mcp"
	mcpServerVersion = "1.0.0"

	// toolCallTimeout 是单次工具调用的上限：后端自己的查询超时是 6–10 秒，
	// 再加上 429 退避重试（最多 4 次），45 秒足够跑完且不会让客户端无限等。
	toolCallTimeout = 45 * time.Second
)

// supportedProtocolVersions 从新到旧。initialize 时只回客户端要的那一版；
// 客户端没给或不认识，就回默认的最新版（MCP 允许服务端这样选）。
var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

func main() {
	logger := log.New(os.Stderr, "sigmark-mcp: ", 0)

	client, err := newAPIClientFromEnv()
	if err != nil {
		logger.Printf("配置无法解析：%v", err)
		os.Exit(2)
	}
	client.logger = logger

	if err := newRPCServer(newToolset(client), logger).serve(os.Stdin, os.Stdout); err != nil {
		logger.Printf("stdio 通道中断：%v", err)
		os.Exit(1)
	}
}

// rpcServer 是协议层：只关心 JSON-RPC 的封装、方法分派和错误码，
// 具体的工具语义全在 toolset 里。拆开是为了让协议测试不用碰 HTTP。
type rpcServer struct {
	tools  *toolset
	logger *log.Logger
}

func newRPCServer(tools *toolset, logger *log.Logger) *rpcServer {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &rpcServer{tools: tools, logger: logger}
}

// rpcRequest 用 json.RawMessage 保留 id 的原始类型（数字或字符串）：
// 客户端用什么类型的 id，响应里必须原样还回去，否则它自己的请求-响应配对会断。
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// serve 是 stdio 主循环。约定是一行一条 JSON-RPC 消息；空行忽略
// （有些客户端会在消息之间留空行，忽略比报错更实用）。
//
// 每一行处理完立刻 Flush：MCP 客户端按「发一条、等一条」工作，
// 把响应攒在缓冲区里会让它以为服务端卡死。
func (s *rpcServer) serve(in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, 64<<10)
	writer := bufio.NewWriter(out)

	for {
		line, readErr := reader.ReadBytes('\n')
		if payload := bytes.TrimSpace(line); len(payload) > 0 {
			if response, ok := s.handleMessage(payload); ok {
				if _, err := writer.Write(response); err != nil {
					return err
				}
				if err := writer.WriteByte('\n'); err != nil {
					return err
				}
				if err := writer.Flush(); err != nil {
					return err
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

// handleMessage 接受一行原始字节，返回要写回的整行响应。
// 解析失败也必须回 id=null 的错误对象（JSON-RPC 2.0 规定），不能静默吞掉。
func (s *rpcServer) handleMessage(payload []byte) ([]byte, bool) {
	var req rpcRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return s.encodeError(nil, -32700,
			fmt.Sprintf("请求不是合法的 JSON-RPC 2.0：%v。每条消息必须是单行 JSON 对象。", err), nil), true
	}
	return s.dispatch(req)
}

func (s *rpcServer) dispatch(req rpcRequest) ([]byte, bool) {
	// 没有 id 的是通知（notification）：按规范不许回响应。
	// 典型序列是 initialize（有 id）→ notifications/initialized（无 id）。
	notification := len(req.ID) == 0
	if notification && !strings.HasPrefix(req.Method, "notifications/") {
		// 通知里的未知方法同样不许回包；这里只是提前返回，不做其他处理。
		return nil, false
	}

	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		return s.encodeError(req.ID, -32600,
			fmt.Sprintf("jsonrpc 必须是 \"2.0\"，收到 %q。", req.JSONRPC), nil), true
	}

	switch req.Method {
	case "initialize":
		return s.initialize(req), true
	case "ping":
		return s.encodeResult(req.ID, map[string]any{}), true
	case "tools/list":
		return s.encodeResult(req.ID, map[string]any{"tools": s.tools.list()}), true
	case "tools/call":
		return s.toolsCall(req), true
	default:
		if strings.HasPrefix(req.Method, "notifications/") {
			// notifications/initialized、notifications/cancelled 之类：安静接收。
			return nil, false
		}
		if notification {
			return nil, false
		}
		return s.encodeError(req.ID, -32601,
			fmt.Sprintf("不支持的 MCP 方法 %q；本 server 只实现 initialize / ping / tools/list / tools/call。先调 initialize 与 tools/list。", req.Method), nil), true
	}
}

// initialize 的响应必须让客户端知道三件事：谈成哪个协议版本、有哪些能力、
// 服务端是谁。capabilities 只声明 tools —— 声明了没实现的能力，客户端会去调，
// 调不到就是它的错误报告，而不是我们的。
func (s *rpcServer) initialize(req rpcRequest) []byte {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	// 参数解析失败不致命：initialize 的协商字段缺失时按默认版返回即可，
	// 这是客户端兼容性最省事的一侧。
	_ = json.Unmarshal(req.Params, &params)

	negotiated := negotiateProtocolVersion(params.ProtocolVersion)
	instructions := "SigMark 设备取证后端的只读入口。工具只读，不会写库、不会改报告。" +
		"默认返回裁剪过的结果（只保留 severity=high/warn 的检查项，长字符串截断到 120 字）；" +
		"需要完整结果时给 verbose=true。" +
		"evidence_verify 是纯离线验签，不发任何网络请求；其余工具需要 SIGMARK_API_BASE 指向在跑的后端，" +
		"并且 SIGMARK_ADMIN_TOKEN 必须是后端 .env 里的 ADMIN_TOKEN。"

	return s.encodeResult(req.ID, map[string]any{
		"protocolVersion": negotiated,
		"capabilities": map[string]any{
			"tools": map[string]any{},
		},
		"serverInfo": map[string]any{
			"name":    mcpServerName,
			"version": mcpServerVersion,
		},
		"instructions": instructions,
	})
}

func negotiateProtocolVersion(requested string) string {
	for _, version := range supportedProtocolVersions {
		if requested == version {
			return version
		}
	}
	return mcpProtocolVersion
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// toolsCall 分两层错误：
//   - 协议层错误（参数不是 JSON、工具名未知）走 JSON-RPC error，客户端能直接指出调用姿势不对；
//   - 工具执行失败走 isError=true 的 result，模型能读到「发生了什么 + 下一步做什么」。
//
// 这个区分很重要：把「后端 401」当协议错误抛出，客户端会以为 MCP 坏了；
// 把它放进工具结果，模型才有机会自己改参数或提示人去配 token。
func (s *rpcServer) toolsCall(req rpcRequest) []byte {
	var params toolCallParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return s.encodeError(req.ID, -32602,
			fmt.Sprintf("tools/call 的 params 必须是对象，且含 name 与 arguments：%v。", err), nil)
	}
	if strings.TrimSpace(params.Name) == "" {
		return s.encodeError(req.ID, -32602, "tools/call 缺少 name；先调 tools/list 拿到工具名。", nil)
	}

	tool, ok := s.tools.byName[params.Name]
	if !ok {
		available := s.tools.names()
		return s.encodeError(req.ID, -32602,
			fmt.Sprintf("未知工具 %q。可用工具：%s。先调 tools/list 看每个工具的参数，避免凭记忆猜参数。",
				params.Name, strings.Join(available, "、")),
			map[string]any{"availableTools": available})
	}

	args := params.Arguments
	if args == nil {
		args = map[string]any{}
	}

	ctx, cancel := context.WithTimeout(context.Background(), toolCallTimeout)
	defer cancel()

	started := time.Now()
	payload, err := tool.invoke(ctx, args)
	if err != nil {
		s.logger.Printf("tools/call %s 失败（%s）：%s", tool.name, time.Since(started).Round(time.Millisecond), err)
		return s.encodeResult(req.ID, toolErrorResult(err))
	}
	s.logger.Printf("tools/call %s 完成（%s）", tool.name, time.Since(started).Round(time.Millisecond))
	return s.encodeResult(req.ID, map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": renderJSON(payload)},
		},
		"isError": false,
	})
}

// toolErrorResult 把内部错误翻译成模型能直接照做的文本。
// 关键约束：绝不把后端的原始响应体整段塞进来（那既浪费上下文，又可能带内部细节），
// 只给「发生了什么 + 下一步做什么」。
func toolErrorResult(err error) map[string]any {
	payload := map[string]any{
		"error":        "internal_error",
		"whatHappened": "工具执行时出现未预期错误；MCP 没有把原始响应体抛出来。",
		"nextSteps": []string{
			"重试一次这次调用。",
			"如果重复失败，把工具名与参数形状（不要贴 token）发回维护者，并查看 MCP 进程的 stderr。",
		},
	}

	var apiErr *apiError
	if errors.As(err, &apiErr) {
		payload["error"] = apiErr.Code
		payload["whatHappened"] = apiErr.What
		payload["nextSteps"] = apiErr.Next
		if apiErr.Status != 0 {
			payload["httpStatus"] = apiErr.Status
		}
		return toolResult(payload)
	}

	var failure *toolFailure
	if errors.As(err, &failure) {
		payload["error"] = failure.Code
		payload["whatHappened"] = failure.What
		payload["nextSteps"] = failure.Next
		return toolResult(payload)
	}

	if errors.Is(err, context.DeadlineExceeded) {
		payload["error"] = "timeout"
		payload["whatHappened"] = fmt.Sprintf("这次调用超过了 %s 还没有返回。", toolCallTimeout)
		payload["nextSteps"] = []string{
			"确认后端是否在跑（/readyz）、数据库是否可用；后端查询自身的超时是 6–10 秒，超过它通常说明后端在忙或连不上库。",
			"缩小请求范围后重试（例如 core_families 提高 min_reports、rom_review 指定 baseline）。",
		}
	}
	return toolResult(payload)
}

func toolResult(payload map[string]any) map[string]any {
	return map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": renderJSON(payload)},
		},
		"isError": true,
	}
}

func (s *rpcServer) encodeResult(id json.RawMessage, result any) []byte {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	raw, err := marshalJSON(rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
	if err != nil {
		// 走到这里说明结果本身不可序列化——这是编码 bug，但仍然要给客户端一条合法响应。
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"服务端编码响应失败"}}`)
	}
	return raw
}

func (s *rpcServer) encodeError(id json.RawMessage, code int, message string, data any) []byte {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	raw, err := marshalJSON(rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message, Data: data}})
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"服务端编码错误响应失败"}}`)
	}
	return raw
}
