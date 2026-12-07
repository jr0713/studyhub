package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type LLMMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var (
	errOutputTruncated = errors.New("模型输出被 max_tokens 截断")
	errThinkingOnly    = errors.New("模型只返回了思考内容，没有最终答案")
)

func (s *Server) httpClient() *http.Client {
	return &http.Client{Timeout: 240 * time.Second}
}

func endpointFor(format, base, path, defaultBase string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if b == "" {
		b = defaultBase
	}
	if strings.HasSuffix(b, path) {
		return b
	}
	if format == "anthropic" && strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + path
}

func openAIEndpoint(base string) string {
	return endpointFor("openai", base, "/chat/completions", "https://api.openai.com/v1")
}

func anthropicEndpoint(base string) string {
	return endpointFor("anthropic", base, "/v1/messages", "https://api.anthropic.com")
}

// llmComplete 发起一次非流式对话，返回完整回复文本。
func (s *Server) llmComplete(ctx context.Context, cfg LLMSettings, system string, messages []LLMMessage, temperature float64, maxTokens int) (string, error) {
	if !cfg.Configured() {
		return "", errors.New("尚未配置 AI 模型")
	}
	if err := s.checkTokenBudget(ctx); err != nil {
		return "", err
	}
	cfg.Format = strings.ToLower(strings.TrimSpace(cfg.Format))
	if cfg.Format == "" {
		cfg.Format = "openai"
	}

	var url string
	var payload map[string]any
	headers := map[string]string{"Content-Type": "application/json"}

	if cfg.Format == "anthropic" {
		url = anthropicEndpoint(cfg.BaseURL)
		if maxTokens <= 0 {
			maxTokens = 2048
		}
		payload = map[string]any{
			"model":       cfg.Model,
			"system":      system,
			"messages":    toAnthropicMessages(messages),
			"temperature": temperature,
			"max_tokens":  maxTokens,
		}
		headers["x-api-key"] = cfg.APIKey
		headers["anthropic-version"] = "2023-06-01"
	} else {
		url = openAIEndpoint(cfg.BaseURL)
		msgs := make([]LLMMessage, 0, len(messages)+1)
		if strings.TrimSpace(system) != "" {
			msgs = append(msgs, LLMMessage{Role: "system", Content: system})
		}
		msgs = append(msgs, messages...)
		payload = map[string]any{
			"model":       cfg.Model,
			"messages":    msgs,
			"temperature": temperature,
		}
		if maxTokens > 0 {
			payload["max_tokens"] = maxTokens
		}
		if cfg.APIKey != "" {
			headers["Authorization"] = "Bearer " + cfg.APIKey
		}
	}

	body, _ := json.Marshal(payload)
	promptText := promptForEstimate(system, messages)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("请求模型服务失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("模型服务返回 %d: %s", resp.StatusCode, truncateRunes(string(raw), 400))
	}
	if cfg.Format == "anthropic" {
		var out struct {
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"content"`
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			StopReason string `json:"stop_reason"`
			Error      *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return "", fmt.Errorf("解析模型响应失败: %s", truncateRunes(string(raw), 300))
		}
		if out.Error != nil {
			return "", errors.New(out.Error.Message)
		}
		var sb, thinking strings.Builder
		types := make([]string, 0, len(out.Content))
		for _, c := range out.Content {
			types = append(types, c.Type)
			switch c.Type {
			case "text":
				sb.WriteString(c.Text)
			case "thinking":
				thinking.WriteString(c.Thinking)
			}
		}
		var actual *LLMUsage
		if out.Usage.InputTokens+out.Usage.OutputTokens > 0 {
			actual = &LLMUsage{
				PromptTokens:     out.Usage.InputTokens,
				CompletionTokens: out.Usage.OutputTokens,
				TotalTokens:      out.Usage.InputTokens + out.Usage.OutputTokens,
			}
		}
		if sb.Len() == 0 {
			s.recordLLMUsage(ctx, cfg, promptText, thinking.String(), actual)
			if out.StopReason == "max_tokens" {
				return "", fmt.Errorf("%w（completion_tokens=%d）", errOutputTruncated, out.Usage.OutputTokens)
			}
			if thinking.Len() > 0 {
				return "", fmt.Errorf("%w（stop_reason=%s, content_types=%s）", errThinkingOnly, out.StopReason, strings.Join(types, ","))
			}
			return "", fmt.Errorf("模型未返回文本内容（stop_reason=%s, content_types=%s）", out.StopReason, strings.Join(types, ","))
		}
		s.recordLLMUsage(ctx, cfg, promptText, sb.String(), actual)
		if out.StopReason == "max_tokens" {
			return sb.String(), fmt.Errorf("%w（completion_tokens=%d）", errOutputTruncated, out.Usage.OutputTokens)
		}
		return sb.String(), nil
	}

	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("解析模型响应失败: %s", truncateRunes(string(raw), 300))
	}
	if out.Error != nil {
		return "", errors.New(out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return "", errors.New("模型未返回内容")
	}
	reply := out.Choices[0].Message.Content
	var actual *LLMUsage
	if out.Usage.TotalTokens > 0 || out.Usage.PromptTokens+out.Usage.CompletionTokens > 0 {
		total := out.Usage.TotalTokens
		if total == 0 {
			total = out.Usage.PromptTokens + out.Usage.CompletionTokens
		}
		actual = &LLMUsage{
			PromptTokens:     out.Usage.PromptTokens,
			CompletionTokens: out.Usage.CompletionTokens,
			TotalTokens:      total,
		}
	}
	s.recordLLMUsage(ctx, cfg, promptText, reply, actual)
	if len(out.Choices) > 0 && out.Choices[0].FinishReason == "length" {
		return reply, fmt.Errorf("%w（completion_tokens=%d）", errOutputTruncated, out.Usage.CompletionTokens)
	}
	return reply, nil
}

// llmStream 流式对话，每收到一段增量调用 onDelta。
func (s *Server) llmStream(ctx context.Context, cfg LLMSettings, system string, messages []LLMMessage, temperature float64, maxTokens int, onDelta func(string) error) (string, error) {
	if !cfg.Configured() {
		return "", errors.New("尚未配置 AI 模型")
	}
	if err := s.checkTokenBudget(ctx); err != nil {
		return "", err
	}
	cfg.Format = strings.ToLower(strings.TrimSpace(cfg.Format))
	if cfg.Format == "" {
		cfg.Format = "openai"
	}

	var url string
	var payload map[string]any
	headers := map[string]string{"Content-Type": "application/json", "Accept": "text/event-stream"}

	if cfg.Format == "anthropic" {
		url = anthropicEndpoint(cfg.BaseURL)
		if maxTokens <= 0 {
			maxTokens = 2048
		}
		payload = map[string]any{
			"model":       cfg.Model,
			"system":      system,
			"messages":    toAnthropicMessages(messages),
			"temperature": temperature,
			"max_tokens":  maxTokens,
			"stream":      true,
		}
		headers["x-api-key"] = cfg.APIKey
		headers["anthropic-version"] = "2023-06-01"
	} else {
		url = openAIEndpoint(cfg.BaseURL)
		msgs := make([]LLMMessage, 0, len(messages)+1)
		if strings.TrimSpace(system) != "" {
			msgs = append(msgs, LLMMessage{Role: "system", Content: system})
		}
		msgs = append(msgs, messages...)
		payload = map[string]any{
			"model":       cfg.Model,
			"messages":    msgs,
			"temperature": temperature,
			"stream":      true,
		}
		if maxTokens > 0 {
			payload["max_tokens"] = maxTokens
		}
		if cfg.APIKey != "" {
			headers["Authorization"] = "Bearer " + cfg.APIKey
		}
	}

	body, _ := json.Marshal(payload)
	promptText := promptForEstimate(system, messages)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("请求模型服务失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", fmt.Errorf("模型服务返回 %d: %s", resp.StatusCode, truncateRunes(string(raw), 400))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	var full strings.Builder
	usagePrompt, usageCompletion := 0, 0
	defer func() {
		var actual *LLMUsage
		if usagePrompt+usageCompletion > 0 {
			actual = &LLMUsage{
				PromptTokens:     usagePrompt,
				CompletionTokens: usageCompletion,
				TotalTokens:      usagePrompt + usageCompletion,
			}
		}
		if full.Len() > 0 || actual != nil {
			s.recordLLMUsage(ctx, cfg, promptText, full.String(), actual)
		}
	}()
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		if cfg.Format == "anthropic" {
			var ev struct {
				Type  string `json:"type"`
				Delta struct {
					Text string `json:"text"`
				} `json:"delta"`
				Message struct {
					Usage struct {
						InputTokens int `json:"input_tokens"`
					} `json:"usage"`
				} `json:"message"`
				Usage struct {
					InputTokens  int `json:"input_tokens"`
					OutputTokens int `json:"output_tokens"`
				} `json:"usage"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				continue
			}
			if ev.Type == "error" && ev.Error != nil {
				return full.String(), errors.New(ev.Error.Message)
			}
			if ev.Message.Usage.InputTokens > 0 {
				usagePrompt = ev.Message.Usage.InputTokens
			}
			if ev.Usage.InputTokens > 0 {
				usagePrompt = ev.Usage.InputTokens
			}
			if ev.Usage.OutputTokens > 0 {
				usageCompletion = ev.Usage.OutputTokens
			}
			if ev.Type == "content_block_delta" && ev.Delta.Text != "" {
				full.WriteString(ev.Delta.Text)
				if err := onDelta(ev.Delta.Text); err != nil {
					return full.String(), err
				}
			}
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return full.String(), errors.New(chunk.Error.Message)
		}
		if chunk.Usage != nil {
			if chunk.Usage.PromptTokens > 0 {
				usagePrompt = chunk.Usage.PromptTokens
			}
			if chunk.Usage.CompletionTokens > 0 {
				usageCompletion = chunk.Usage.CompletionTokens
			}
			if chunk.Usage.TotalTokens > usagePrompt+usageCompletion {
				usageCompletion = chunk.Usage.TotalTokens - usagePrompt
			}
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			txt := chunk.Choices[0].Delta.Content
			full.WriteString(txt)
			if err := onDelta(txt); err != nil {
				return full.String(), err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return full.String(), err
	}
	return full.String(), nil
}

func promptForEstimate(system string, messages []LLMMessage) string {
	var sb strings.Builder
	sb.WriteString(system)
	for _, m := range messages {
		sb.WriteString("\n")
		sb.WriteString(m.Content)
	}
	return sb.String()
}

func toAnthropicMessages(messages []LLMMessage) []map[string]string {
	out := make([]map[string]string, 0, len(messages))
	for _, m := range messages {
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		out = append(out, map[string]string{"role": role, "content": m.Content})
	}
	return out
}
