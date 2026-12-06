// Package ai is the HTTP client for the internal Python (FastAPI) AI service.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Client struct {
	base  string
	token string
	http  *http.Client
}

// New returns nil when base is empty (AI disabled).
func New(base, token string) *Client {
	if base == "" {
		return nil
	}
	return &Client{base: base, token: token, http: &http.Client{Timeout: 120 * time.Second}}
}

func (c *Client) Enabled() bool { return c != nil }

type Tag struct {
	Name  string  `json:"name"`
	Score float64 `json:"score"`
}

type Face struct {
	Box       [4]float64 `json:"box"` // x,y,w,h normalised 0..1
	Score     float64    `json:"score"`
	Embedding []float32  `json:"embedding"`
}

type AnalyzeResult struct {
	Tags      []Tag     `json:"tags"`
	Embedding []float32 `json:"embedding"`
	Model     string    `json:"model"`
	Faces     []Face    `json:"faces"`
	OCR       string    `json:"ocr"`
	Ran       []string  `json:"ran"`
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("X-Internal-Token", c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return fmt.Errorf("ai service %s %s: %d %s", method, path, res.StatusCode, string(b))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Analyze asks the service to inspect an image that lives under the shared data dir.
func (c *Client) Analyze(ctx context.Context, relPath string, tasks []string) (*AnalyzeResult, error) {
	var r AnalyzeResult
	err := c.do(ctx, "POST", "/v1/analyze", map[string]any{"path": relPath, "tasks": tasks}, &r)
	return &r, err
}

func (c *Client) EmbedText(ctx context.Context, text string) ([]float32, error) {
	var r struct {
		Embedding []float32 `json:"embedding"`
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := c.do(ctx, "POST", "/v1/embed/text", map[string]any{"text": text}, &r)
	return r.Embedding, err
}

func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	var r map[string]any
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := c.do(ctx, "GET", "/healthz", nil, &r)
	return r, err
}
