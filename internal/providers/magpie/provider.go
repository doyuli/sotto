package magpie

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"sotto/internal/providers/internal/chat"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// Options use zero for automatic port discovery and an empty model for
// automatic selection when the gateway lists a single chat model.
type Options struct {
	Port  int
	Model string
}

const (
	magpieDefaultPort = 3425
	// ClientID identifies Sotto to the local gateway, including compatible services.
	ClientID = "magpie-sotto"
)

var magpieHTTPClient = &http.Client{
	Transport: chat.Transport(),
	CheckRedirect: func(*http.Request, []*http.Request) error {
		// Both discovery and translation must stay on the verified local port.
		return http.ErrUseLastResponse
	},
}

type Gateway struct {
	Port                int
	Models              []string
	supportsNoReasoning map[string]bool
}

func (g Gateway) SelectModel(preferred string) (string, error) {
	switch {
	case len(g.Models) == 0:
		return "", usermessage.New("请先在 Magpie 添加可用的模型")
	case preferred != "" && !slices.Contains(g.Models, preferred):
		return "", usermessage.New("所选模型已不可用，请重新选择")
	case preferred != "":
		return preferred, nil
	case len(g.Models) == 1:
		return g.Models[0], nil
	default:
		return "", usermessage.New("请选择 Magpie 模型")
	}
}

func magpieBaseURL(port int) string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

func (g Gateway) CompatibleURL() string {
	return magpieBaseURL(g.Port) + "/v1"
}

func magpieSettingsPort() int {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return 0
		}
		dir = filepath.Join(home, ".config")
	}
	file, err := os.Open(filepath.Join(dir, "magpie", "settings.json"))
	if err != nil {
		return 0
	}
	defer file.Close()
	var settings struct {
		Port int
	}
	if err := json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&settings); err != nil ||
		settings.Port < 1 || settings.Port > 65535 {
		return 0
	}
	return settings.Port
}

// Discover verifies the gateway before allowing model or translation requests.
func Discover(ctx context.Context, port int) (Gateway, error) {
	ports := []int{port}
	if port == 0 {
		ports = []int{magpieDefaultPort}
		if saved := magpieSettingsPort(); saved != 0 && saved != magpieDefaultPort {
			ports = append([]int{saved}, ports...)
		}
	}
	for _, candidate := range ports {
		base := magpieBaseURL(candidate)
		var hello struct {
			Name string
		}
		probeCtx, cancel := context.WithTimeout(ctx, time.Second)
		err := magpieGET(probeCtx, base+"/api/hello", &hello)
		cancel()
		if ctx.Err() != nil {
			return Gateway{}, ctx.Err()
		}
		if err != nil || hello.Name != "magpie" {
			continue
		}
		var catalog struct {
			Data []struct {
				ID              string
				ReasoningLevels []string `json:"reasoning_levels"`
			}
		}
		catalogCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = magpieGET(catalogCtx, base+"/v1/models", &catalog)
		cancel()
		if ctx.Err() != nil {
			return Gateway{}, ctx.Err()
		}
		if err != nil {
			return Gateway{Port: candidate}, usermessage.Explain(err, "无法读取 Magpie 模型列表，请重试")
		}
		gateway := Gateway{Port: candidate, supportsNoReasoning: make(map[string]bool, len(catalog.Data))}
		for _, model := range catalog.Data {
			if _, seen := gateway.supportsNoReasoning[model.ID]; !seen && strings.TrimSpace(model.ID) != "" {
				gateway.supportsNoReasoning[model.ID] = slices.Contains(model.ReasoningLevels, "none")
				gateway.Models = append(gateway.Models, model.ID)
			}
		}
		return gateway, nil
	}
	if port != 0 {
		return Gateway{}, usermessage.New("指定端口未发现 Magpie，请检查端口和运行状态")
	}
	return Gateway{}, usermessage.New("请先启动 Magpie")
}

func magpieGET(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create Magpie request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+ClientID)
	resp, err := magpieHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("send Magpie request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Magpie returned HTTP %d", resp.StatusCode)
	}
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("read Magpie response: %w", err)
	}
	if len(body) > limit {
		return fmt.Errorf("Magpie response exceeds %d bytes", limit)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode Magpie response: %w", err)
	}
	return nil
}

// Magpie resolves the local gateway and model once per translation, including
// across chunks when the source needs more than one chat request.
type Provider struct {
	endpoint         string
	model            string
	disableReasoning bool
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "magpie", Name: "Magpie",
		Model: true, Port: true, Instructions: true, Modes: true,
		AddHint: "本地网关服务",
	}
}

func (m Provider) Connect(ctx context.Context, opts Options) (Provider, error) {
	if m.endpoint != "" {
		return m, nil
	}
	gateway, err := Discover(ctx, opts.Port)
	if err != nil {
		return Provider{}, err
	}
	model, err := gateway.SelectModel(opts.Model)
	if err != nil {
		return Provider{}, err
	}
	return Provider{
		endpoint:         gateway.CompatibleURL() + "/chat/completions",
		model:            model,
		disableReasoning: gateway.supportsNoReasoning[model],
	}, nil
}

func (m Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	return m.translate(ctx, req, conn, false, nil)
}

func (m Provider) Stream(ctx context.Context, req service.Request, conn service.Connection, emit func(service.Result)) (service.Result, error) {
	return m.translate(ctx, req, conn, true, emit)
}

func (m Provider) translate(ctx context.Context, req service.Request, conn service.Connection, stream bool, emit func(service.Result)) (service.Result, error) {
	prompt, err := chat.Prepare(req, conn, "Magpie", nil)
	if err != nil {
		return service.Result{}, err
	}
	prompt.TrimQuotes = true
	prompt.MapError = mapError
	m, err = m.Connect(ctx, Options{Port: conn.Port, Model: conn.Model})
	if err != nil {
		return service.Result{}, err
	}
	payload := map[string]any{
		"model": m.model,
	}
	if m.disableReasoning {
		payload["reasoning_effort"] = "none"
	}
	return prompt.Complete(ctx, magpieHTTPClient, m.endpoint, ClientID, payload, stream, emit)
}

func mapError(code, kind string) error {
	if chat.IsOpenAIQuotaError(code, kind) {
		return errors.New("额度不足，请检查服务商账户或切换模型")
	}
	return nil
}
