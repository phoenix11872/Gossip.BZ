package llm

import "strings"

const (
	approxCharsPerToken  = 4
	perMessageTokenExtra = 4
)

func EstimateTokens(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	n := (len(trimmed) + approxCharsPerToken - 1) / approxCharsPerToken
	if n < 1 {
		return 1
	}
	return n
}

func EstimateHistoryTokens(summary string, msgs []ChatMessage) int {
	total := EstimateTokens(summary)
	for _, m := range msgs {
		t := EstimateTokens(m.Content)
		if t > 0 {
			total += t + perMessageTokenExtra
		}
	}
	return total
}
