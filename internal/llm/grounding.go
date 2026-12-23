package llm

import (
	"regexp"
	"strconv"
	"strings"

	"Gossipz.BZ/internal/vectorstore"
)

const DefaultNoInfoAnswer = "I couldn't find relevant information in the uploaded documents to answer your question."

var (
	sourcesUsedLineRe = regexp.MustCompile(`(?i)^(?:\*\*|__|` + "`" + `)?\s*SOURCES_USED\s*(?:\*\*|__)?\s*:\s*(.*)$`)
	positiveIntRe     = regexp.MustCompile(`\d+`)
	noneTokenRe       = regexp.MustCompile(`(?i)\b(?:none|n/a|nil|null)\b`)
	inlineCitationRe  = regexp.MustCompile(`\[([^\]]+)\]`)

	insufficientContextPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(?:provided|uploaded|given|available)?\s*(?:document(?:s)?\s+context|documents?|context(?:\s+snippets?)?|snippets?)\s+(?:does\s+not|doesn't|do\s+not|don't)\s+(?:contain|have|include|provide|mention|cover|specify|address|state|discuss)\b`),
		regexp.MustCompile(`(?i)\b(?:couldn't|could\s+not|cannot|can't|unable\s+to)\s+find\s+(?:any\s+)?(?:relevant\s+)?information\b`),
		regexp.MustCompile(`(?i)\b(?:not\s+enough|insufficient)\s+information\b.*\b(?:document(?:s)?|context|snippet(?:s)?|answer)\b`),
		regexp.MustCompile(`(?i)\b(?:no\s+information|nothing)\b.*\bin\s+the\s+(?:provided|uploaded|given|available)?\s*(?:document(?:s)?|context|snippet(?:s)?)\b`),
		regexp.MustCompile(`(?i)\bnot\s+(?:mentioned|found|covered|included|available|present|specified|stated|provided)\s+in\s+the\s+(?:provided|uploaded|given|available)?\s*(?:document(?:s)?|context|snippet(?:s)?)\b`),
		regexp.MustCompile(`(?i)\b(?:cannot|can't|unable\s+to)\s+answer\b.*\b(?:provided|uploaded|given)\s+(?:document(?:s)?|context|snippet(?:s)?)\b`),
	}
)

func ResolveGroundedResponse(rawAnswer string, hits []vectorstore.HIT) (string, []vectorstore.HIT) {
	cleanAnswer, found, indices, explicitNone := extractSourcesUsedLine(rawAnswer)

	if len(hits) == 0 {
		if cleanAnswer == "" && explicitNone {
			return DefaultNoInfoAnswer, []vectorstore.HIT{}
		}
		return cleanAnswer, []vectorstore.HIT{}
	}

	if found {
		if explicitNone {
			if cleanAnswer == "" {
				cleanAnswer = DefaultNoInfoAnswer
			}
			return cleanAnswer, []vectorstore.HIT{}
		}
		if selected := selectHitsByIndices(hits, indices); len(selected) > 0 {
			return cleanAnswer, selected
		}
	}

	if cited := filterCitedHits(cleanAnswer, hits); len(cited) > 0 {
		return cleanAnswer, cited
	}

	if isInsufficientContextAnswer(cleanAnswer) {
		return cleanAnswer, []vectorstore.HIT{}
	}

	out := make([]vectorstore.HIT, len(hits))
	copy(out, hits)
	return cleanAnswer, out
}

func extractSourcesUsedLine(raw string) (cleanAnswer string, found bool, indices []int, explicitNone bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, nil, false
	}

	lines := strings.Split(trimmed, "\n")
	lastIdx := len(lines) - 1
	for lastIdx >= 0 && strings.TrimSpace(lines[lastIdx]) == "" {
		lastIdx--
	}
	if lastIdx < 0 {
		return "", false, nil, false
	}

	lastLine := strings.TrimSpace(lines[lastIdx])
	match := sourcesUsedLineRe.FindStringSubmatch(lastLine)
	if match == nil {
		return trimmed, false, nil, false
	}

	cleanAnswer = strings.TrimSpace(strings.Join(lines[:lastIdx], "\n"))
	val := strings.TrimSpace(match[1])
	val = strings.TrimRight(val, "*_`.,; ")
	val = strings.TrimLeft(val, "*_` ")

	if val == "" || val == "[]" || val == "0" {
		return cleanAnswer, true, nil, true
	}

	numMatches := positiveIntRe.FindAllString(val, -1)
	if len(numMatches) > 0 {
		parsed := make([]int, 0, len(numMatches))
		for _, tok := range numMatches {
			n, err := strconv.Atoi(tok)
			if err == nil && n > 0 {
				parsed = append(parsed, n)
			}
		}
		if len(parsed) > 0 {
			return cleanAnswer, true, parsed, false
		}
		return cleanAnswer, true, nil, true
	}

	if noneTokenRe.MatchString(val) {
		return cleanAnswer, true, nil, true
	}

	return cleanAnswer, false, nil, false
}

func selectHitsByIndices(hits []vectorstore.HIT, indices []int) []vectorstore.HIT {
	wanted := make(map[int]struct{}, len(indices))
	for _, idx := range indices {
		if idx >= 1 && idx <= len(hits) {
			wanted[idx-1] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return nil
	}

	selected := make([]vectorstore.HIT, 0, len(wanted))
	for i, h := range hits {
		if _, ok := wanted[i]; ok {
			selected = append(selected, h)
		}
	}
	return selected
}

func filterCitedHits(answer string, hits []vectorstore.HIT) []vectorstore.HIT {
	matches := inlineCitationRe.FindAllStringSubmatch(answer, -1)
	if len(matches) == 0 {
		return nil
	}

	brackets := make([]string, 0, len(matches))
	for _, m := range matches {
		if inner := strings.ToLower(strings.TrimSpace(m[1])); inner != "" {
			brackets = append(brackets, inner)
		}
	}
	if len(brackets) == 0 {
		return nil
	}

	cited := make([]vectorstore.HIT, 0, len(hits))
	for _, h := range hits {
		fn := strings.ToLower(strings.TrimSpace(h.FileName))
		if fn == "" {
			continue
		}
		for _, b := range brackets {
			if strings.Contains(b, fn) {
				cited = append(cited, h)
				break
			}
		}
	}
	return cited
}

func isInsufficientContextAnswer(answer string) bool {
	if strings.TrimSpace(answer) == "" {
		return true
	}
	for _, re := range insufficientContextPatterns {
		if re.MatchString(answer) {
			return true
		}
	}
	return false
}
