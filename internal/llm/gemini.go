package llm

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/genai"
)

type GenerateResult struct {
	Answer           string
	PromptTokens     int64
	CompletionTokens int64
}

type Generator interface {
	Generate(ctx context.Context, systemPrompt, userPrompt string) (GenerateResult, error)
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
	contents := []*genai.Content{
		genai.NewContentFromText(userPrompt, genai.RoleUser),
	}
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

