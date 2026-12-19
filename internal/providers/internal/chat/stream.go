package chat

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Each callback is a cumulative snapshot, so Ready can restore a stream without
// replaying tokens. Only content from the first choice is translation text.
func readChatStream(reader io.Reader, label string, classify ErrorMapper, anonymous bool, emit func(string)) (chatChoice, error) {
	var choice chatChoice
	var text strings.Builder
	var data strings.Builder
	hasData := false
	consume := func() (bool, error) {
		if !hasData {
			return false, nil
		}
		payload := data.String()
		data.Reset()
		hasData = false
		if payload == "[DONE]" {
			return true, nil
		}
		var chunk struct {
			Choices []struct {
				Index int `json:"index"`
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return false, fmt.Errorf("%s：解析流式响应：%w", label, err)
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return false, chatResponseError(label, classify, http.StatusOK, anonymous, []byte(payload))
		}
		for _, part := range chunk.Choices {
			if part.Index != 0 {
				continue
			}
			if part.Delta.Content != "" {
				if len(part.Delta.Content) > maxChatTextBytes-text.Len() {
					return false, fmt.Errorf("%s：译文过长，请缩短原文后重试", label)
				}
				text.WriteString(part.Delta.Content)
				choice.Message.Content = text.String()
				if emit != nil {
					emit(choice.Message.Content)
				}
			}
			if part.FinishReason != "" {
				choice.FinishReason = part.FinishReason
			}
		}
		return false, nil
	}
	scanner := bufio.NewScanner(reader)
	// The scanner bounds individual lines; the builder also bounds multiline
	// events, including separators and empty data fields.
	scanner.Buffer(make([]byte, 4096), maxChatEventBytes+16)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			done, err := consume()
			if err != nil {
				return choice, err
			}
			if done {
				return choice, chatCompletionError(choice, label)
			}
		} else if strings.HasPrefix(line, "data:") {
			value := strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
			separator := 0
			if hasData {
				separator = 1
			}
			if len(value) > maxChatEventBytes-data.Len()-separator {
				return choice, fmt.Errorf("%s：单条响应过大，请缩短原文后重试", label)
			}
			if hasData {
				data.WriteByte('\n')
			}
			data.WriteString(value)
			hasData = true
		}
	}
	if err := scanner.Err(); err != nil {
		if err == bufio.ErrTooLong {
			return choice, fmt.Errorf("%s：单条响应过大，请缩短原文后重试", label)
		}
		return choice, fmt.Errorf("%s：读取流式响应：%w", label, err)
	}
	// Accept a final event without a trailing blank line, but never silently
	// treat an interrupted stream as a complete translation.
	done, err := consume()
	if err != nil {
		return choice, err
	}
	if !done && choice.FinishReason == "" {
		return choice, fmt.Errorf("%s：连接中断，译文未完成，请重试", label)
	}
	return choice, chatCompletionError(choice, label)
}

func chatCompletionError(choice chatChoice, label string) error {
	switch choice.FinishReason {
	case "length":
		return fmt.Errorf("%s：译文被截断，请缩短原文后重试", label)
	case "content_filter":
		return fmt.Errorf("%s：译文被服务拦截，请修改原文后重试", label)
	case "", "stop":
	default:
		return fmt.Errorf("%s：未完成翻译，请重试", label)
	}
	if strings.TrimSpace(choice.Message.Content) == "" {
		return fmt.Errorf("%s：未返回译文", label)
	}
	return nil
}
