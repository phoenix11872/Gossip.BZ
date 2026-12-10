package chunking

import (
	"context"
	"strings"
	"testing"

	docs "Gossipz.BZ/internal/Documents"
)

func TestMarkdownSplitter_PopulatesSectionHeadingsAndSkipsFences(t *testing.T) {
	md := strings.Join([]string{
		"# API Reference",
		"",
		"Intro paragraph describing the service.",
		"",
		"## Authentication",
		"",
		"Use Bearer JWT tokens in the Authorization header.",
		"",
		"```bash",
		"# not a heading inside code fence",
		"curl -H 'Authorization: Bearer token' https://api.example.com",
		"```",
		"",
		"### Refresh Tokens",
		"",
		"Call POST /oauth/refresh with your refresh_token to rotate credentials.",
	}, "\n")

	splitter := NewMarkDownSplitter(180, 20)
	chunks, err := splitter.Chunk(context.Background(), docs.Document{
		DocumentUid: "doc-1",
		FileName:    "api-reference.md",
		Content:     md,
	})
	if err != nil {
		t.Fatalf("Chunk() error = %v", err)
	}
	if len(chunks) == 0 {
		t.Fatalf("expected non-empty chunks")
	}

	var sawAuth, sawRefresh, sawFakeFenceHeading bool
	for _, ch := range chunks {
		if strings.Contains(ch.SectionHeading, "not a heading") {
			sawFakeFenceHeading = true
		}
		if strings.Contains(ch.Text, "Bearer JWT") && strings.Contains(ch.SectionHeading, "API Reference > Authentication") {
			sawAuth = true
		}
		if strings.Contains(ch.Text, "/oauth/refresh") && strings.Contains(ch.SectionHeading, "API Reference > Authentication > Refresh Tokens") {
			sawRefresh = true
		}
	}

	if sawFakeFenceHeading {
		t.Fatalf("code fence comment should not be parsed as heading")
	}
	if !sawAuth {
		t.Fatalf("expected Authentication heading breadcrumb on JWT chunk, got chunks: %+v", chunks)
	}
	if !sawRefresh {
		t.Fatalf("expected nested Refresh Tokens breadcrumb on refresh chunk, got chunks: %+v", chunks)
	}
}
