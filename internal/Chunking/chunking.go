package chunking

import (
	"context"
	"fmt"
	"strings"

	docs "Gossipz.BZ/internal/Documents"
	"github.com/tmc/langchaingo/textsplitter"
)

type Splitter struct {
	name     string
	splitter textsplitter.TextSplitter
}

type headingEntry struct {
	offset int
	path   string
}

func NewMarkDownSplitter(chunkSize int, overlap int) *Splitter {
	return &Splitter{
		name: "markdown",
		splitter: textsplitter.NewMarkdownTextSplitter(
			textsplitter.WithChunkSize(chunkSize),
			textsplitter.WithChunkOverlap(overlap),
		),
	}
}

func NewRecursiveCharacterTextSplitter(chunkSize, overlap int) *Splitter {
	return &Splitter{
		name: "recursive character",
		splitter: textsplitter.NewRecursiveCharacter(
			textsplitter.WithChunkSize(chunkSize),
			textsplitter.WithChunkOverlap(overlap),
		),
	}
}

func (s *Splitter) Name() string { return s.name }

func (s *Splitter) Chunk(_ context.Context, doc docs.Document) ([]Chunk, error) {
	parts, err := s.splitter.SplitText(doc.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to split text: %w", err)
	}
	headings := extractHeadings(doc.Content)
	cursor := 0
	lastHeading := ""
	out := make([]Chunk, 0, len(parts))
	for _, part := range parts {
		text := strings.TrimSpace(part)
		if text == "" {
			continue
		}
		start, end := locate(doc.Content, text, cursor)
		if start >= 0 {
			cursor = start + 1
		}
		if heading, ok := headingFor(headings, start, end); ok {
			lastHeading = heading
		}
		out = append(out, Chunk{
			Text: text,
			Metadata: Metadata{
				DocumentUid:    doc.DocumentUid,
				FileName:       doc.FileName,
				Index:          len(out),
				Start:          start,
				End:            end,
				SectionHeading: lastHeading,
			},
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no chunks found")
	}
	return out, nil
}

func extractHeadings(content string) []headingEntry {
	type levelHeading struct {
		level int
		title string
	}

	var entries []headingEntry
	var stack []levelHeading
	inFence := false
	offset := 0

	for offset < len(content) {
		lineEnd := strings.IndexByte(content[offset:], '\n')
		var line string
		nextOffset := len(content)
		if lineEnd >= 0 {
			line = content[offset : offset+lineEnd]
			nextOffset = offset + lineEnd + 1
		} else {
			line = content[offset:]
		}

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			offset = nextOffset
			continue
		}

		if !inFence {
			if level, title, ok := parseATXHeading(trimmed); ok {
				for len(stack) > 0 && stack[len(stack)-1].level >= level {
					stack = stack[:len(stack)-1]
				}
				stack = append(stack, levelHeading{level: level, title: title})

				parts := make([]string, len(stack))
				for i, item := range stack {
					parts[i] = item.title
				}
				entries = append(entries, headingEntry{
					offset: offset,
					path:   strings.Join(parts, " > "),
				})
			}
		}
		offset = nextOffset
	}
	return entries
}

func parseATXHeading(trimmed string) (int, string, bool) {
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	level := 0
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || level >= len(trimmed) || trimmed[level] != ' ' {
		return 0, "", false
	}
	title := strings.TrimSpace(trimmed[level:])
	title = strings.TrimRight(title, "#")
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, "", false
	}
	return level, title, true
}

func headingFor(headings []headingEntry, start, end int) (string, bool) {
	if len(headings) == 0 || start < 0 {
		return "", false
	}
	best := ""
	found := false
	for _, h := range headings {
		if h.offset <= start {
			best = h.path
			found = true
			continue
		}
		if end > start && h.offset < end {
			best = h.path
			found = true
			break
		}
		break
	}
	return best, found
}

func locate(content string, text string, from int) (int, int) {
	if from > len(content) {
		from = 0
	}
	if start, end := indexFrom(content, text, from); start >= 0 {
		return start, end
	}
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if start, _ := indexFrom(content, line, from); start >= 0 {
			end := start + len(text)
			if end > len(content) {
				end = len(content)
			}
			return start, end
		}
	}
	return -1, -1
}

func indexFrom(content, needle string, from int) (int, int) {
	if needle == "" {
		return -1, -1
	}
	if from >= 0 && from < len(content) {
		if rel := strings.Index(content[from:], needle); rel >= 0 {
			return from + rel, from + rel + len(needle)
		}
	}
	if abs := strings.Index(content, needle); abs >= 0 {
		return abs, abs + len(needle)
	}
	return -1, -1
}
