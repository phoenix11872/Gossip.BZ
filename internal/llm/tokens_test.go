package llm

import "testing"

func TestEstimateTokens(t *testing.T) {
	if got := EstimateTokens("   "); got != 0 {
		t.Fatalf("expected 0 for whitespace, got %d", got)
	}
	if got := EstimateTokens("abcd"); got != 1 {
		t.Fatalf("expected 1 for 4 chars, got %d", got)
	}
	if got := EstimateTokens("abcdefghij"); got != 3 {
		t.Fatalf("expected 3 for 10 chars, got %d", got)
	}
}

func TestEstimateHistoryTokens(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "user", Content: "12345678"},
		{Role: "assistant", Content: "1234567812345678"},
	}
	got := EstimateHistoryTokens("1234", msgs)
	want := 1 + (2 + perMessageTokenExtra) + (4 + perMessageTokenExtra)
	if got != want {
		t.Fatalf("EstimateHistoryTokens() = %d, want %d", got, want)
	}
}
