package assistant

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

// Dims is the embedding size stored in assistant.embeddings.
const Dims = 512

// AIClient talks to the Python AI service.
type AIClient struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func (c *AIClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{} // chat streams run long; requests carry a context deadline instead
}

func (c *AIClient) post(ctx context.Context, path string, body any, accept string) (*http.Response, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", accept)
	if c.Token != "" {
		req.Header.Set("X-Internal-Token", c.Token)
	}
	res, err := c.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("ai service: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		res.Body.Close()
		return nil, fmt.Errorf("ai service: %s %s: %d %s", http.MethodPost, path, res.StatusCode, raw)
	}
	return res, nil
}

// Embedding is what /v1/embed returns.
type Embedding struct {
	Model   string      `json:"model"`
	Vectors [][]float32 `json:"vectors"`
}

// Embed embeds documents for retrieval.
func (c *AIClient) Embed(ctx context.Context, texts []string) (Embedding, error) {
	var out Embedding
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := c.post(ctx, "/v1/embed", map[string]any{"texts": texts, "kind": "document"}, "application/json")
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return out, err
	}
	if len(out.Vectors) != len(texts) {
		return out, errors.New("ai service: wrong number of vectors")
	}
	for _, v := range out.Vectors {
		if len(v) != Dims {
			return out, fmt.Errorf("ai service: embeddings have %d dimensions, want %d", len(v), Dims)
		}
	}
	return out, nil
}

// ChatRequest is one turn sent to the AI service.
type ChatRequest struct {
	SessionID   string     `json:"sessionId"`
	UserID      string     `json:"userId"`
	City        ChatCity   `json:"city"`
	Area        string     `json:"area"`
	History     []ChatTurn `json:"history"`
	Message     string     `json:"message"`
	QuickAction string     `json:"quickAction,omitempty"`
	Now         time.Time  `json:"now"`
	UserName    string     `json:"userName"`
	Language    string     `json:"language"` // en | hi | te: the reply's language
}

// ChatCity is the city the session is about.
type ChatCity struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// ChatTurn is an earlier message.
type ChatTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Event is one server-sent event from the AI service.
type Event struct {
	Name string
	Data json.RawMessage
}

// Chat streams a reply. fn is called for each event; returning an error
// stops the stream.
func (c *AIClient) Chat(ctx context.Context, req ChatRequest, fn func(Event) error) error {
	res, err := c.post(ctx, "/v1/chat", req, "text/event-stream")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return readSSE(res.Body, fn)
}

// readSSE parses a text/event-stream body.
func readSSE(r io.Reader, fn func(Event) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	var ev Event
	var data []string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if len(data) > 0 || ev.Name != "" {
				ev.Data = json.RawMessage(strings.Join(data, "\n"))
				if ev.Name == "" {
					ev.Name = "message"
				}
				if err := fn(ev); err != nil {
					return err
				}
			}
			ev, data = Event{}, nil
		case strings.HasPrefix(line, ":"):
			// comment / keep-alive
		case strings.HasPrefix(line, "event:"):
			ev.Name = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[len("data:"):], " "))
		}
	}
	return sc.Err()
}
