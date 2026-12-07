package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultHTTPTimeout   = 5 * time.Second
	defaultNamespace     = "gossipz"
	defaultSearchLimit   = 5
	maxResponseBodyBytes = 4 << 20
)

var _ Store = (*AgentMemoryClient)(nil)

type AgentMemoryClient struct {
	baseURL    string
	namespace  string
	httpClient *http.Client
	transport  *http.Transport
}

func NewAgentMemoryClient(baseURL, namespace string, timeout time.Duration) (*AgentMemoryClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("memory server base URL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid memory server URL %q", baseURL)
	}
	if strings.TrimSpace(namespace) == "" {
		namespace = defaultNamespace
	}
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &AgentMemoryClient{
		baseURL:   baseURL,
		namespace: strings.TrimSpace(namespace),
		transport: transport,
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
	}, nil
}

func (c *AgentMemoryClient) Close() error {
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
	return nil
}

type tagFilter struct {
	Eq string `json:"eq,omitempty"`
}

type searchRequestPayload struct {
	Text              *string    `json:"text,omitempty"`
	UserID            *tagFilter `json:"user_id,omitempty"`
	SessionID         *tagFilter `json:"session_id,omitempty"`
	Namespace         *tagFilter `json:"namespace,omitempty"`
	Limit             int        `json:"limit,omitempty"`
	DistanceThreshold *float32   `json:"distance_threshold,omitempty"`
}

type apiMemoryRecord struct {
	ID                      string     `json:"id"`
	Text                    string     `json:"text"`
	UserID                  string     `json:"user_id,omitempty"`
	SessionID               string     `json:"session_id,omitempty"`
	Namespace               string     `json:"namespace,omitempty"`
	MemoryType              string     `json:"memory_type,omitempty"`
	Topics                  []string   `json:"topics,omitempty"`
	Entities                []string   `json:"entities,omitempty"`
	DiscreteMemoryExtracted string     `json:"discrete_memory_extracted,omitempty"`
	Dist                    *float32   `json:"dist,omitempty"`
	CreatedAt               *time.Time `json:"created_at,omitempty"`
}

type createMemoryRequestPayload struct {
	Memories    []apiMemoryRecord `json:"memories"`
	Deduplicate bool              `json:"deduplicate"`
}

type searchResponsePayload struct {
	Memories []apiMemoryRecord `json:"memories"`
	Total    int               `json:"total"`
}

func (c *AgentMemoryClient) Health(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodGet, c.baseURL+"/v1/health", nil, nil)
}

func (c *AgentMemoryClient) Search(ctx context.Context, params SearchParams) ([]Record, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}

	payload := searchRequestPayload{
		Limit:             limit,
		DistanceThreshold: params.DistanceThreshold,
	}

	if q := strings.TrimSpace(params.Query); q != "" {
		payload.Text = &q
	}
	if uid := strings.TrimSpace(params.UserID); uid != "" {
		if err := ValidateUserID(uid); err != nil {
			return nil, err
		}
		payload.UserID = &tagFilter{Eq: uid}
	}
	if sid := strings.TrimSpace(params.SessionID); sid != "" {
		payload.SessionID = &tagFilter{Eq: sid}
	}
	ns := strings.TrimSpace(params.Namespace)
	if ns == "" {
		ns = c.namespace
	}
	if ns != "" {
		payload.Namespace = &tagFilter{Eq: ns}
	}

	var resp searchResponsePayload
	if err := c.doJSON(ctx, http.MethodPost, c.baseURL+"/v1/long-term-memory/search", payload, &resp); err != nil {
		return nil, fmt.Errorf("search long-term memory: %w", err)
	}

	records := make([]Record, 0, len(resp.Memories))
	for _, m := range resp.Memories {
		text := strings.TrimSpace(m.Text)
		if text == "" {
			continue
		}
		records = append(records, Record{
			ID:         m.ID,
			Text:       text,
			UserID:     m.UserID,
			SessionID:  m.SessionID,
			Namespace:  m.Namespace,
			MemoryType: NormalizeMemoryType(m.MemoryType),
			Topics:     m.Topics,
			Entities:   m.Entities,
			Distance:   m.Dist,
			CreatedAt:  m.CreatedAt,
		})
	}
	return records, nil
}

func (c *AgentMemoryClient) Store(ctx context.Context, records []Record) error {
	if len(records) == 0 {
		return nil
	}

	apiRecords := make([]apiMemoryRecord, 0, len(records))
	for _, r := range records {
		text := strings.TrimSpace(r.Text)
		if text == "" {
			continue
		}
		id := strings.TrimSpace(r.ID)
		if id == "" {
			id = uuid.NewString()
		}
		uid := strings.TrimSpace(r.UserID)
		if uid != "" {
			if err := ValidateUserID(uid); err != nil {
				return err
			}
		}
		ns := strings.TrimSpace(r.Namespace)
		if ns == "" {
			ns = c.namespace
		}

		apiRecords = append(apiRecords, apiMemoryRecord{
			ID:                      id,
			Text:                    text,
			UserID:                  uid,
			SessionID:               strings.TrimSpace(r.SessionID),
			Namespace:               ns,
			MemoryType:              NormalizeMemoryType(r.MemoryType),
			Topics:                  SanitizeTags(r.Topics),
			Entities:                SanitizeTags(r.Entities),
			DiscreteMemoryExtracted: "t",
		})
	}
	if len(apiRecords) == 0 {
		return nil
	}

	payload := createMemoryRequestPayload{
		Memories:    apiRecords,
		Deduplicate: true,
	}
	if err := c.doJSON(ctx, http.MethodPost, c.baseURL+"/v1/long-term-memory/", payload, nil); err != nil {
		return fmt.Errorf("store long-term memory: %w", err)
	}
	return nil
}

func (c *AgentMemoryClient) Delete(ctx context.Context, memoryIDs []string) error {
	if len(memoryIDs) == 0 {
		return nil
	}

	q := url.Values{}
	for _, rawID := range memoryIDs {
		id := strings.TrimSpace(rawID)
		if err := ValidateMemoryID(id); err != nil {
			return err
		}
		q.Add("memory_ids", id)
	}

	endpoint := c.baseURL + "/v1/long-term-memory?" + q.Encode()
	if err := c.doJSON(ctx, http.MethodDelete, endpoint, nil, nil); err != nil {
		return fmt.Errorf("delete long-term memory: %w", err)
	}
	return nil
}

func (c *AgentMemoryClient) doJSON(ctx context.Context, method, endpoint string, reqBody any, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("http %s %s: %w", method, endpoint, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	limited := io.LimitReader(resp.Body, maxResponseBodyBytes)
	rawResp, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(rawResp))
		if len(msg) > 256 {
			msg = msg[:256]
		}
		return fmt.Errorf("memory server returned status %d: %s", resp.StatusCode, msg)
	}

	if out != nil && len(rawResp) > 0 {
		if err := json.Unmarshal(rawResp, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
