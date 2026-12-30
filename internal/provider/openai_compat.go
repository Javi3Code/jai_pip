package provider

// OpenAICompatProvider is the declared "openai_compat" connector: a local
// OpenAI-compatible HTTP endpoint (e.g. http://127.0.0.1:8010/v1, model
// neutrino-2). It speaks only the public OpenAI-compatible surface the host's
// local endpoints serve — GET <base>/models for the live catalogue and POST
// <base>/v1/chat/completions (non-streaming) for one chat turn — with the Go
// standard library only and no credentials/auth header (local endpoints, no
// cloud).
//
// URL normalization: the base may be declared with or without a trailing
// /v1. The catalogue is GET <base>/models when the base ends in /v1, else
// GET <base>/v1/models; chat is always POST <base>/v1/chat/completions.
//
// Honesty: a missing URL is a named configuration error, an unreachable or
// non-2xx endpoint fails naming the connector (exit 2 at the CLI), and an
// empty reply content (for example a reasoning-only truncation) is an honest
// failure wrapping agent.ErrEmptyModelReply naming that the endpoint returned
// no content — never a silent empty success.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

const (
	// OpenAICompatName is the declared connector name.
	OpenAICompatName = "openai_compat"
	// OpenAICompatEnvVar declares the local endpoint URL when -openai-url is
	// not set.
	OpenAICompatEnvVar = "PIP_OPENAI_URL"
	// DefaultOpenAICompatTimeout bounds one openai_compat call when the
	// caller's context carries no deadline of its own: a generous bound
	// covering cold local model loads/swaps.
	DefaultOpenAICompatTimeout = 5 * time.Minute
	// maxOpenAICompatBodyBytes bounds how much of one response body PIP
	// ingests into memory.
	maxOpenAICompatBodyBytes = 8 << 20
	// maxOpenAICompatErrorPreview bounds the upstream error-body preview
	// carried in a non-2xx diagnostic.
	maxOpenAICompatErrorPreview = 200
)

// OpenAICompatProvider adapts a local OpenAI-compatible endpoint to
// agent.Provider.
//
// Memory context is per-call (the loop passes it through ctx) and model
// observation uses the per-call context seam (agent.ObserveModel), so one
// shared provider instance serves concurrent `pip serve` requests without
// cross-request leakage.
type OpenAICompatProvider struct {
	// URL is the local endpoint base URL (with or without a trailing /v1).
	URL string
	// Timeout bounds one call when the caller's context carries no deadline;
	// zero (or negative) uses DefaultOpenAICompatTimeout.
	Timeout time.Duration
	// DefaultModel is sent as the chat body's "model" when no explicit model
	// selection is set (SetModel / -model); empty keeps the empty value (the
	// endpoint decides).
	DefaultModel string

	// modelMu guards lastModel: the direct-call accessor Model() reads the
	// model identity observed in the most recent reply. Run/serve calls carry
	// their model through the per-call context seam and never mutate it.
	modelMu sync.Mutex
	// lastModel is the model identity observed in the most recent reply.
	lastModel string

	// selectedMu guards selectedModel: the declared model selection sent as
	// the chat body's "model".
	selectedMu sync.RWMutex
	// selectedModel is the effective model id; empty keeps the default.
	selectedModel string
}

// Configure sets the connector's declared endpoint URL and call timeout. An
// absent URL fails closed naming the connector and its declaration surface.
func (p *OpenAICompatProvider) Configure(rawURL string, timeout time.Duration) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return fmt.Errorf("%s: endpoint URL is required (-openai-url or env %s)", OpenAICompatName, OpenAICompatEnvVar)
	}
	p.URL = rawURL
	p.Timeout = timeout
	return nil
}

// SetModel declares the model id sent as the chat body's "model". Empty
// clears the selection (the endpoint/default decides).
func (p *OpenAICompatProvider) SetModel(model string) {
	p.selectedMu.Lock()
	p.selectedModel = strings.TrimSpace(model)
	p.selectedMu.Unlock()
}

// ConfiguredModel returns the declared model selection (empty means the
// endpoint's default decides).
func (p *OpenAICompatProvider) ConfiguredModel() string {
	p.selectedMu.RLock()
	defer p.selectedMu.RUnlock()
	return p.selectedModel
}

// Name implements agent.Provider.
func (p *OpenAICompatProvider) Name() string { return OpenAICompatName }

// ObservesModelPerCall implements agent.PerCallModelReporter (F11): the
// provider reports each observed reply model into the run's per-call
// observation sink (agent.ObserveModel), so concurrent runs sharing one
// provider instance each read only their own reply.
func (p *OpenAICompatProvider) ObservesModelPerCall() {}

// Model implements agent.ModelReporter: the model identity observed in the
// most recent reply for direct callers outside a run. Empty is the honest
// none state — never a guessed or configured value.
func (p *OpenAICompatProvider) Model() string {
	p.modelMu.Lock()
	defer p.modelMu.Unlock()
	return p.lastModel
}

// setObservedModel records the model identity of one successfully parsed
// reply. It overwrites: a reply without a model records the honest empty
// state, never a stale value from an earlier reply.
func (p *OpenAICompatProvider) setObservedModel(model string) {
	p.modelMu.Lock()
	defer p.modelMu.Unlock()
	p.lastModel = strings.TrimSpace(model)
}

// baseV1 returns the normalized base URL ending in /v1 (accepting a declared
// base with or without a trailing /v1 and trailing slash).
func (p *OpenAICompatProvider) baseV1() (string, error) {
	raw := strings.TrimSpace(p.URL)
	if raw == "" {
		return "", fmt.Errorf("%s: endpoint URL is not configured (-openai-url or env %s)", OpenAICompatName, OpenAICompatEnvVar)
	}
	base := strings.TrimRight(raw, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base, nil
}

// effectiveModel is the chat body's model: the selected model, else the
// provider's declared default (possibly empty).
func (p *OpenAICompatProvider) effectiveModel() string {
	if m := p.ConfiguredModel(); m != "" {
		return m
	}
	return strings.TrimSpace(p.DefaultModel)
}

// callContext bounds one call when the caller's context carries no deadline
// of its own.
func (p *OpenAICompatProvider) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = DefaultOpenAICompatTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

// doJSON performs one HTTP request against the local endpoint (no auth
// header) and returns the response body. Non-2xx statuses and transport
// failures are named errors carrying the connector name.
func (p *OpenAICompatProvider) doJSON(ctx context.Context, method, url string, payload any) ([]byte, error) {
	ctx, cancel := p.callContext(ctx)
	defer cancel()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("%s: cannot encode request: %v", OpenAICompatName, err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, fmt.Errorf("%s: %s %s: %v", OpenAICompatName, method, url, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %s %s: %w", OpenAICompatName, method, url, ctx.Err())
		}
		return nil, fmt.Errorf("%s: %s %s: %v", OpenAICompatName, method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOpenAICompatBodyBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %s %s: %w", OpenAICompatName, method, url, ctx.Err())
		}
		return nil, fmt.Errorf("%s: %s %s: cannot read response body: %v", OpenAICompatName, method, url, err)
	}
	if len(data) > maxOpenAICompatBodyBytes {
		return nil, fmt.Errorf("%s: %s %s: response body exceeded the %d-byte ingestion bound", OpenAICompatName, method, url, maxOpenAICompatBodyBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		preview := strings.TrimSpace(string(data))
		if len(preview) > maxOpenAICompatErrorPreview {
			preview = preview[:maxOpenAICompatErrorPreview] + "…"
		}
		if preview != "" {
			return nil, fmt.Errorf("%s: %s %s returned HTTP %d: %s", OpenAICompatName, method, url, resp.StatusCode, preview)
		}
		return nil, fmt.Errorf("%s: %s %s returned HTTP %d", OpenAICompatName, method, url, resp.StatusCode)
	}
	return data, nil
}

// ListModels lists the endpoint's live chat-capable catalogue: GET
// <base>/models (with the base normalized to end in /v1), parsed from the
// OpenAI-style {"data":[{"id":...,"model_type"?:...}]} document and filtered
// with the same chat-capable rule the omlx catalogue uses. Fail closed: an
// unreachable/non-2xx endpoint, empty or malformed document is a named error,
// never a silent default list.
func (p *OpenAICompatProvider) ListModels(ctx context.Context) ([]ModelInfo, error) {
	base, err := p.baseV1()
	if err != nil {
		return nil, err
	}
	data, err := p.doJSON(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	models, err := ParseOpenAIModels(data)
	if err != nil {
		return nil, fmt.Errorf("%s: models: malformed catalogue: %v", OpenAICompatName, err)
	}
	return ChatCapable(models), nil
}

// ParseOpenAIModels parses the OpenAI-style {"data":[{"id":...}]} catalogue
// into the pinned ModelInfo projection, fail-closed: empty output, a
// non-object document, a missing/non-array data field, a malformed entry or
// an entry without an id is a named error.
func ParseOpenAIModels(data []byte) ([]ModelInfo, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty catalogue output")
	}
	if trimmed[0] != '{' {
		return nil, errors.New("expected a JSON object")
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return nil, err
	}
	rawData, ok := doc["data"]
	if !ok {
		return nil, errors.New("missing data array")
	}
	trimmedData := bytes.TrimSpace(rawData)
	if len(trimmedData) == 0 || trimmedData[0] != '[' {
		return nil, errors.New("data is not a JSON array")
	}
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(trimmedData, &raw); err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(raw))
	for i, entry := range raw {
		var id string
		rawID, ok := entry["id"]
		if !ok || json.Unmarshal(rawID, &id) != nil || strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("entry %d: missing or invalid id", i)
		}
		modelType := ""
		if rawType, ok := entry["model_type"]; ok {
			var s string
			if json.Unmarshal(rawType, &s) == nil {
				modelType = normalizeModelType(s)
			}
		}
		maxModelLen := 0
		if rawLen, ok := entry["max_model_len"]; ok {
			var n int
			if json.Unmarshal(rawLen, &n) == nil {
				maxModelLen = n
			} else {
				var f float64
				if json.Unmarshal(rawLen, &f) == nil {
					maxModelLen = int(f)
				}
			}
		}
		ownedBy := ""
		if rawOwned, ok := entry["owned_by"]; ok {
			_ = json.Unmarshal(rawOwned, &ownedBy)
		}
		out = append(out, ModelInfo{
			ID:          id,
			Type:        modelType,
			MaxModelLen: maxModelLen,
			OwnedBy:     ownedBy,
		})
	}
	return out, nil
}

// chatMessage is one OpenAI-style chat message.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatPayload is the non-streaming chat request body.
type chatPayload struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

// Chat implements the provider conversation call: one non-streaming POST
// <base>/v1/chat/completions carrying the model and the conversation, with
// the reply text read from choices[0].message.content. Every failure names
// the connector; an empty content is an honest failure naming that the
// endpoint returned no content (wrapping agent.ErrEmptyModelReply).
func (p *OpenAICompatProvider) Chat(ctx context.Context, system string, messages []Message) (string, error) {
	if len(messages) == 0 {
		return "", fmt.Errorf("%s: chat: conversation carries no messages", OpenAICompatName)
	}
	for i, m := range messages {
		if m.Role == "" {
			return "", fmt.Errorf("%s: chat: message %d has an empty role", OpenAICompatName, i)
		}
		if m.Text == "" {
			return "", fmt.Errorf("%s: chat: message %d (%s) has empty text", OpenAICompatName, i, m.Role)
		}
	}
	base, err := p.baseV1()
	if err != nil {
		return "", err
	}
	bodyMessages := make([]chatMessage, 0, len(messages)+1)
	if system != "" {
		bodyMessages = append(bodyMessages, chatMessage{Role: "system", Content: system})
	}
	for _, m := range messages {
		bodyMessages = append(bodyMessages, chatMessage{Role: m.Role, Content: m.Text})
	}
	payload := chatPayload{Model: p.effectiveModel(), Messages: bodyMessages}
	data, err := p.doJSON(ctx, http.MethodPost, base+"/chat/completions", payload)
	if err != nil {
		return "", err
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("%s: chat: malformed response: %v", OpenAICompatName, err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s: chat: endpoint returned no choices", OpenAICompatName)
	}
	if !agent.ObserveModel(ctx, out.Model) {
		p.setObservedModel(out.Model)
	}
	content := strings.TrimSpace(out.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("%s: chat: endpoint returned no content: %w", OpenAICompatName, agent.ErrEmptyModelReply)
	}
	return content, nil
}

// Converse implements agent.ConversationProvider: the loop's conversational
// turn maps one-to-one onto the OpenAI chat messages.
func (p *OpenAICompatProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	turns := make([]Message, len(messages))
	for i, m := range messages {
		turns[i] = Message{Role: m.Role, Text: m.Text}
	}
	return p.Chat(ctx, system, turns)
}

// Plan implements agent.Provider: one chat call asking for the ordered plan
// steps; the reply's non-empty lines are the steps.
func (p *OpenAICompatProvider) Plan(ctx context.Context, prompt string, c agent.Contract) ([]string, error) {
	var b strings.Builder
	b.WriteString("You are PIP, a mini agent working over a repository contract.\n")
	fmt.Fprintf(&b, "Repo: %s\n", c.Name)
	if len(c.Tasks) > 0 {
		b.WriteString("Tasks:\n")
		for _, task := range c.Tasks {
			fmt.Fprintf(&b, "- %s\n", task)
		}
	}
	fmt.Fprintf(&b, "Task: %s\n", prompt)
	b.WriteString("Reply with the ordered plan steps, one step per line, no numbering and no commentary.")
	text, err := p.Chat(ctx, agent.SystemPrompt, []Message{{Role: "user", Text: b.String()}})
	if err != nil {
		return nil, err
	}
	steps := splitLines(text)
	if len(steps) == 0 {
		return nil, fmt.Errorf("%s: plan: reply carried no steps", OpenAICompatName)
	}
	return steps, nil
}

// Act implements agent.Provider: one chat call per step; the reply text is
// the observation.
func (p *OpenAICompatProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	var b strings.Builder
	b.WriteString("You are PIP, a mini agent working over a repository contract.\n")
	fmt.Fprintf(&b, "Task: %s\n", prompt)
	fmt.Fprintf(&b, "Step: %s\n", step)
	b.WriteString("Reply with the observation for this step.")
	text, err := p.Chat(ctx, agent.SystemPrompt, []Message{{Role: "user", Text: b.String()}})
	if err != nil {
		return "", err
	}
	if text == "" {
		return "", fmt.Errorf("%s: act %q: reply was empty", OpenAICompatName, step)
	}
	return text, nil
}
