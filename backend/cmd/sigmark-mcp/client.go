package main

// 与后端管理端 API 说话的客户端。
//
// 三条纪律，都来自踩过的坑：
//  1. **遇 429 必须退避**：管理端限流是 6 rps / 突发 20，智能体并发调用工具时几乎必然撞上。
//     不重试的结果是「模型看到一堆失败」，它会开始编造结论。
//  2. **401 要给下一步**：令牌错和令牌缺是两种不同的补救动作，必须分开说。
//  3. **错误里绝不带原始响应体**：那既是上下文浪费，也可能把内部细节带进别的对话。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// apiError 是「后端明确告诉我失败了」的那一类错误：它有状态码、有成因、有补救动作。
type apiError struct {
	Code   string
	What   string
	Next   []string
	Status int
}

func (e *apiError) Error() string { return e.Code + "：" + e.What }

type apiClient struct {
	base   string
	token  string
	http   *http.Client
	logger *log.Logger
}

func newAPIClientFromEnv() (*apiClient, error) {
	base := strings.TrimSpace(os.Getenv("SIGMARK_API_BASE"))
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	base = strings.TrimRight(base, "/")
	if _, err := url.Parse(base); err != nil {
		return nil, &toolFailure{
			Code: "bad_config",
			What: fmt.Sprintf("SIGMARK_API_BASE=%q 不是合法 URL。", base),
			Next: []string{"把它改成后端地址，例如 http://192.168.1.114:48272。"},
		}
	}
	token := strings.TrimSpace(os.Getenv("SIGMARK_ADMIN_TOKEN"))
	if token == "" {
		return nil, &toolFailure{
			Code: "missing_token",
			What: "没有设置 SIGMARK_ADMIN_TOKEN，所有需要读后端的工具都会 401。",
			Next: []string{
				"把后端 backend/.env 里的 ADMIN_TOKEN 值放进 MCP 进程的环境变量 SIGMARK_ADMIN_TOKEN。",
				"不要把它写进任何会提交的文件；用启动脚本或客户端的环境变量配置注入。",
			},
		}
	}
	return &apiClient{
		base:   base,
		token:  token,
		http:   &http.Client{Timeout: 60 * time.Second},
		logger: log.New(os.Stderr, "sigmark-mcp ", log.LstdFlags),
	}, nil
}

// get 取一个 JSON 对象。query 可以为 nil。
func (c *apiClient) get(ctx context.Context, path string, query url.Values) (map[string]any, error) {
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return c.do(ctx, http.MethodGet, target, nil)
}

// postJSON 把 body 编码后 POST 过去。
func (c *apiClient) postJSON(ctx context.Context, path string, body any) (map[string]any, error) {
	raw, err := marshalJSON(body)
	if err != nil {
		return nil, &toolFailure{
			Code: "bad_argument",
			What: "无法把参数编码成 JSON。",
			Next: []string{"检查参数里是否混入了无法序列化的值（例如未闭合的字符串）。"},
		}
	}
	return c.do(ctx, http.MethodPost, c.base+path, raw)
}

// do 是唯一发请求的地方：退避、状态码翻译、错误文案都集中在这里，
// 工具实现里就不再各自处理 HTTP 细节。
func (c *apiClient) do(ctx context.Context, method, target string, body []byte) (map[string]any, error) {
	var lastStatus int
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			// 150ms → 300ms → 600ms：限流的窗口是秒级，退避到这个量级足够，
			// 再长会让智能体等待时间超过它自己的工具超时。
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(150<<uint(attempt-1)) * time.Millisecond):
			}
		}
		request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Authorization", "Bearer "+c.token)
		request.Header.Set("X-SigMark-Admin", "1")
		request.Header.Set("Accept", "application/json")
		if body != nil {
			request.Header.Set("Content-Type", "application/json")
		}

		response, err := c.http.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &toolFailure{
				Code: "backend_unreachable",
				What: "连不上后端（" + c.base + "）。",
				Next: []string{
					"确认后端在跑：GET /readyz 应返回 200。",
					"确认 SIGMARK_API_BASE 指向的是后端实际监听的地址与端口（见 backend/.env 的 LAN_BIND / LAN_PORT）。",
				},
			}
		}
		payload, readErr := io.ReadAll(io.LimitReader(response.Body, 8<<20))
		response.Body.Close()
		lastStatus = response.StatusCode

		if response.StatusCode == http.StatusTooManyRequests {
			c.logger.Printf("429 限流，第 %d 次重试", attempt+1)
			continue
		}
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return nil, &apiError{
				Code:   "unauthorized",
				Status: response.StatusCode,
				What:   fmt.Sprintf("后端拒绝了这次请求（%d）：令牌无效、缺失，或不是管理端令牌。", response.StatusCode),
				Next: []string{
					"SIGMARK_ADMIN_TOKEN 必须是后端 .env 里的 ADMIN_TOKEN（不是 REPOSITORY_READ_TOKEN，那个只能读公开端口）。",
					"确认令牌首尾没有多余空白或换行。",
				},
			}
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			// 只取后端给的短错误码（形如 {"error":"invalid_baseline"}），不回显整段响应体。
			code := shortErrorCode(payload)
			what := fmt.Sprintf("后端返回 %d", response.StatusCode)
			if code != "" {
				what += "（" + code + "）"
			}
			return nil, &apiError{
				Code:   coalesce(code, "backend_error"),
				Status: response.StatusCode,
				What:   what + "。",
				Next:   nextStepsForStatus(response.StatusCode),
			}
		}
		if readErr != nil {
			return nil, readErr
		}
		var decoded map[string]any
		if err := json.Unmarshal(payload, &decoded); err != nil {
			return nil, &toolFailure{
				Code: "bad_payload",
				What: "后端返回的不是 JSON 对象。",
				Next: []string{"确认 SIGMARK_API_BASE 指向的是 SigMark 后端而不是别的服务。"},
			}
		}
		return decoded, nil
	}
	return nil, &apiError{
		Code:   "rate_limited",
		Status: lastStatus,
		What:   "后端持续限流（429），四次退避后仍未成功。",
		Next: []string{
			"降并发：管理端限流是 6 rps / 突发 20，串行调用或减少同时进行的工具调用。",
			"稍等一秒后重试同一个调用。",
		},
	}
}

// shortErrorCode 从错误响应里取出短码，取不到就返回空串。
// 刻意只认 `error` 这一个字符串字段：其它字段可能带内部细节。
func shortErrorCode(payload []byte) string {
	var envelope struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(payload, &envelope) != nil {
		return ""
	}
	text, ok := envelope.Error.(string)
	if !ok {
		return ""
	}
	text = strings.TrimSpace(text)
	if len(text) > 48 {
		return ""
	}
	return text
}

func coalesce(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func nextStepsForStatus(status int) []string {
	switch status {
	case http.StatusNotFound:
		return []string{"确认 id 存在（先调 reports 列表或 device-assets 列表确认），不要凭记忆拼 id。"}
	case http.StatusBadRequest:
		return []string{"参数不合法：baseline 只接受 auto/model/soc/all，报告体必须是对象。"}
	case http.StatusRequestEntityTooLarge:
		return []string{"请求体超过 512KB：只提交报告本身，不要把它和别的东西打包在一起。"}
	default:
		return []string{"重试一次；持续失败时把工具名与参数形状（不含令牌）发回维护者。"}
	}
}

// toolFailure 是「我们自己这边的问题」（配置错、参数错），与后端无关。
type toolFailure struct {
	Code string
	What string
	Next []string
}

func (e *toolFailure) Error() string { return e.Code + "：" + e.What }

var errEvidenceVerifyOffline = errors.New("evidence_verify 是纯离线工具，不发网络请求")
