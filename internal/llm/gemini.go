package llm

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/genai"
)

type ChatMessage struct {
	Role    string
	Content string
}

type GenerateResult struct {
	Answer           string
	PromptTokens     int64
	CompletionTokens int64
}

type Generator interface {
	Generate(ctx context.Context, systemPrompt, userPrompt string) (GenerateResult, error)
	GenerateWithHistory(ctx context.Context, systemPrompt string, history []ChatMessage, userPrompt string) (GenerateResult, error)
}

type GeminiGenerator struct {
	client      *genai.Client
	model       string
	temperature float32
}

func NewGeminiGenerator(client *genai.Client, model string, temperature float32) (*GeminiGenerator, error) {
	if client == nil {
		return nil, fmt.Errorf("genai client is required")
	}
	if strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("llm model is required")
	}
	return &GeminiGenerator{
		client:      client,
		model:       model,
		temperature: temperature,
	}, nil
}

func (g *GeminiGenerator) Generate(ctx context.Context, systemPrompt, userPrompt string) (GenerateResult, error) {
	return g.GenerateWithHistory(ctx, systemPrompt, nil, userPrompt)
}

func (g *GeminiGenerator) GenerateWithHistory(ctx context.Context, systemPrompt string, history []ChatMessage, userPrompt string) (GenerateResult, error) {
	if strings.TrimSpace(userPrompt) == "" {
		return GenerateResult{}, fmt.Errorf("user prompt is empty")
	}
	temp := g.temperature
	cfg := &genai.GenerateContentConfig{
		Temperature: &temp,
	}
	if strings.TrimSpace(systemPrompt) != "" {
		cfg.SystemInstruction = genai.NewContentFromText(systemPrompt, genai.RoleUser)
	}

	contents := make([]*genai.Content, 0, len(history)+1)
	for _, msg := range history {
		text := strings.TrimSpace(msg.Content)
		if text == "" {
			continue
		}
		role := genai.Role(genai.RoleUser)
		switch strings.ToLower(strings.TrimSpace(msg.Role)) {
		case "assistant", "model":
			role = genai.Role(genai.RoleModel)
		}
		contents = append(contents, genai.NewContentFromText(text, role))
	}
	contents = append(contents, genai.NewContentFromText(userPrompt, genai.RoleUser))

	resp, err := g.client.Models.GenerateContent(ctx, g.model, contents, cfg)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("generate content: %w", err)
	}
	answer := strings.TrimSpace(resp.Text())
	if answer == "" {
		return GenerateResult{}, fmt.Errorf("empty response from model")
	}
	result := GenerateResult{
		Answer: answer,
	}
	if resp.UsageMetadata != nil {
		result.PromptTokens = int64(resp.UsageMetadata.PromptTokenCount)
		result.CompletionTokens = int64(resp.UsageMetadata.CandidatesTokenCount)
	}
	return result, nil
}

