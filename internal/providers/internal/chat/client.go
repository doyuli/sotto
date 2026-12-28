package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"sotto/internal/service"
	"sotto/internal/usermessage"
)

func (chat Prompt) Complete(ctx context.Context, client *http.Client, endpoint, key string, payload map[string]any, stream bool, emit func(service.Result)) (service.Result, error) {
	payload["messages"] = chat.messages
	choice, err := requestChatCompletion(ctx, client, endpoint, key, payload, chat, stream, func(text string) {
		if emit != nil {
			emit(chat.result(text, true))
		}
	})
	return chat.result(choice.Message.Content, false), err
}

// Preserve formatting for whole-document tasks, including streamed code.
func (chat Prompt) result(text string, streaming bool) service.Result {
	if chat.mode == service.Translate {
		text = strings.TrimSpace(text)
		if chat.TrimQuotes {
			// These providers sometimes wrap translations in quotes despite the prompt.
			text = strings.Trim(text, "\"'“”‘’")
		}
	}
	return service.Result{Service: chat.id, Mode: chat.mode, Text: text, Streaming: streaming}
}

type chatChoice struct {
	FinishReason string `json:"finish_reason"`
	Message      struct {
		Content string `json:"content"`
	} `json:"message"`
}

var defaultChatClient = newClient()

// Transport lets local discovery share connection pooling while enforcing its own redirect policy.
func Transport() http.RoundTripper { return defaultChatClient.Transport }

func newClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: transport}
}

const (
	invalidChatAddress = "服务地址格式有误，请检查服务设置"
	maxChatJSONBytes   = 1 << 20
	maxChatEventBytes  = 1 << 20
	maxChatTextBytes   = 1 << 20
)

// requestChatCompletion shares the wire protocol between independent services.
func requestChatCompletion(ctx context.Context, client *http.Client, endpoint, key string, payload map[string]any, prompt Prompt, stream bool, emit func(string)) (choice chatChoice, resultErr error) {
	label, classify := prompt.label, prompt.MapError
	ctx, activity := newChatActivity(ctx)
	defer activity.stop()
	defer func() {
		if resultErr == nil {
			return
		}
		// Cancellation can race a clean body EOF; keep the request's actual
		// cause instead of misreporting that race as a broken stream.
		if ctx.Err() != nil && !errors.Is(context.Cause(ctx), errChatIdleTimeout) {
			resultErr = fmt.Errorf("%s：%w", label, ctx.Err())
		}
		var timeout net.Error
		if errors.Is(context.Cause(ctx), errChatIdleTimeout) ||
			(choice.Message.Content != "" && (errors.Is(resultErr, context.DeadlineExceeded) ||
				(errors.As(resultErr, &timeout) && timeout.Timeout()))) {
			resultErr = fmt.Errorf("%w: %w", service.ErrGenerationTimeout, resultErr)
		}
	}()
	if client == nil {
		client = defaultChatClient
	}
	payload["stream"] = stream
	data, err := json.Marshal(payload)
	if err != nil {
		return chatChoice{}, fmt.Errorf("%s：构造请求：%w", label, err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return chatChoice{}, usermessage.Explain(err, label+"："+invalidChatAddress)
	}
	// NewRequest accepts relative URLs, which cannot be sent by the HTTP client.
	if httpReq.URL.Hostname() == "" || (httpReq.URL.Scheme != "http" && httpReq.URL.Scheme != "https") {
		return chatChoice{}, fmt.Errorf("%s：%s", label, invalidChatAddress)
	}
	if key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	} else {
		httpReq.Header.Set("Accept", "application/json")
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return chatChoice{}, fmt.Errorf("%s：%w", label, err)
	}
	defer resp.Body.Close()
	// Receiving headers is not the first body byte: reasoning models may
	// acknowledge the request long before they start sending any events.
	activity.reset(chatFirstByteTimeout)
	if resp.StatusCode != http.StatusOK {
		var body []byte
		// A loopback server can accept requests without a token and still
		// report configuration errors the user can resolve.
		if !prompt.PublicGateway {
			body, err = io.ReadAll(io.LimitReader(chatActivityReader{Reader: resp.Body, activity: activity}, maxChatErrorBytes))
			if err != nil {
				var timeout net.Error
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
					(errors.As(err, &timeout) && timeout.Timeout()) {
					return chatChoice{}, fmt.Errorf("%s：读取错误响应：%w", label, err)
				}
				// The status is still usable when the provider error body is incomplete.
				body = nil
			}
		}
		return chatChoice{}, chatResponseError(label, classify, resp.StatusCode, prompt.PublicGateway, body)
	}
	// Some compatible endpoints ignore stream and return a regular JSON body.
	// Sniff the body since relays may omit or mislabel the content type.
	// Bound retained events and text separately: repeated SSE metadata and
	// discarded reasoning must not consume the translation's size budget.
	reader := bufio.NewReader(chatActivityReader{Reader: resp.Body, activity: activity})
	for {
		b, err := reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return chatChoice{}, fmt.Errorf("%s：未返回译文", label)
			}
			return chatChoice{}, fmt.Errorf("%s：读取响应：%w", label, err)
		}
		if b != ' ' && b != '\n' && b != '\r' && b != '\t' {
			_ = reader.UnreadByte()
			break
		}
	}
	first, err := reader.Peek(1)
	if len(first) == 0 {
		if err == nil || errors.Is(err, io.EOF) {
			return chatChoice{}, fmt.Errorf("%s：未返回译文", label)
		}
		return chatChoice{}, fmt.Errorf("%s：读取响应：%w", label, err)
	}
	if first[0] == '{' {
		var out struct {
			Choices []chatChoice    `json:"choices"`
			Error   json.RawMessage `json:"error"`
			Code    json.RawMessage `json:"code"`
		}
		body, err := io.ReadAll(io.LimitReader(reader, maxChatJSONBytes+1))
		if err != nil {
			return chatChoice{}, fmt.Errorf("%s：读取响应：%w", label, err)
		}
		if len(body) > maxChatJSONBytes {
			return chatChoice{}, fmt.Errorf("%s：响应过大，请缩短原文后重试", label)
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return chatChoice{}, fmt.Errorf("%s：解析响应：%w", label, err)
		}
		if len(out.Error) > 0 && string(out.Error) != "null" {
			return chatChoice{}, chatResponseError(label, classify, http.StatusOK, prompt.PublicGateway, body)
		}
		if len(out.Choices) == 0 {
			// Some gateways use code 0 for success; only a non-zero code is an error.
			if code := strings.Trim(string(out.Code), `"`); code != "" && code != "null" && code != "0" {
				return chatChoice{}, chatResponseError(label, classify, http.StatusOK, prompt.PublicGateway, body)
			}
			return chatChoice{}, fmt.Errorf("%s：空响应", label)
		}
		return out.Choices[0], chatCompletionError(out.Choices[0], label)
	}
	return readChatStream(reader, label, classify, prompt.PublicGateway, emit)
}
