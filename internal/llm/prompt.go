package llm

import (
	"fmt"
	"strings"

	"Gossipz.BZ/internal/vectorstore"
)

type MemoryContext struct {
	Text       string
	MemoryType string
	Topics     []string
}

const RAGSystemPrompt = `You are a helpful question-answering assistant.
Use the conversation summary and recent conversation history only to understand what the user is referring to in follow-up questions.
Answer the user's question using ONLY the provided document context snippets for factual claims.
Cite your sources inline using the format [fileName].
When Long-Term User Memory is provided, use it to personalize your answer, explanations, and code examples to match the user's background, stack, project, and preferences (for example, preferring Go or Python examples if the user works in that language), without contradicting or inventing facts beyond the provided document context.
If the document context does not contain enough information to answer the question, clearly say so instead of guessing, and do not cite any sources.
On the final line of your response, always include a metadata line listing the 1-based context snippet numbers you actually used to answer the question:
- Use "SOURCES_USED: 1, 3" when you used specific context snippets.
- Use "SOURCES_USED: NONE" when the provided document context did not contain enough information to answer the question.`

const RewriteSystemPrompt = `You rewrite follow-up questions into self-contained standalone search queries using the conversation summary and recent conversation history.
Rules:
- Resolve pronouns and implicit references (e.g. "it", "that", "the token") using the conversation context.
- Preserve any document or section names explicitly mentioned by the user.
- Do NOT answer the question.
- Keep the rewritten query concise and faithful to the user's intent.
- If the question is already self-contained, return it unchanged.
- Output ONLY the rewritten question with no quotes or preamble.`

const SummarizeSystemPrompt = `You maintain a concise, factual rolling summary of a technical Q&A conversation.
Rules:
- Merge the previous summary (if provided) with the older conversation turns into a single compact summary.
- Preserve concrete technical entities, endpoints, file names, user goals, constraints, and resolved decisions.
- Omit pleasantries, filler, and redundant repetitions.
- Keep the summary under 180 words and write in plain prose or concise bullet points.`

const FilterExtractSystemPrompt = `You extract optional document and section search filters from a user's question.
Rules:
- Only set "fileName" if the user explicitly refers to a specific document (choose an exact match from the Available Documents list when possible).
- Only set "section" if the user explicitly asks about a specific section or topic heading inside a document.
- If no specific document or section scope is requested, leave the corresponding field empty.
- Output ONLY valid JSON with no markdown prose: {"fileName":"","section":""}`

const MemoryExtractSystemPrompt = `You extract durable, long-term user memories from a single conversation turn.
Extract ONLY persistent user-specific context worth remembering in future sessions:
- User preferences (preferred programming languages, frameworks, coding style, output format)
- User role, team, or active project details (e.g., "User is working on the payments microservice in Go")
- Architectural or technical decisions made by the user

Do NOT extract:
- Generic facts from documentation or the assistant's explanations
- Transient questions, greetings, or one-off debugging steps
- Speculative guesses not explicitly stated by the user

Output ONLY a valid JSON array (no markdown prose or explanation). Each element must follow:
{"text": "Concise third-person fact starting with 'User ...'", "memory_type": "semantic" | "episodic", "topics": ["topic1"], "entities": ["Entity1"]}
Use "semantic" for stable preferences, stack, or project facts, and "episodic" for time-bound events or decisions.
If there is nothing durable to store, return exactly: []`

func BuildRAGUserPrompt(question string, hits []vectorstore.HIT, memories []MemoryContext, conversationSummary string) string {
	var b strings.Builder
	if summary := strings.TrimSpace(conversationSummary); summary != "" {
		b.WriteString("Conversation Summary (earlier turns):\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	}

	if len(memories) > 0 {
		b.WriteString("Long-Term User Memory:\n")
		for _, m := range memories {
			text := strings.TrimSpace(m.Text)
			if text == "" {
				continue
			}
			b.WriteString("- ")
			b.WriteString(text)
			if len(m.Topics) > 0 {
				fmt.Fprintf(&b, " (topics: %s)", strings.Join(m.Topics, ", "))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("Context:\n")
	for i, h := range hits {
		if sec := strings.TrimSpace(h.SectionHeading); sec != "" {
			fmt.Fprintf(&b, "---\n[%d] Source: %s | Section: %s\n%s\n", i+1, h.FileName, sec, h.Text)
		} else {
			fmt.Fprintf(&b, "---\n[%d] Source: %s\n%s\n", i+1, h.FileName, h.Text)
		}
	}
	b.WriteString("---\n\nQuestion:\n")
	b.WriteString(question)
	return b.String()
}

func BuildRewriteUserPrompt(question string, conversationSummary string, history []ChatMessage) string {
	var b strings.Builder
	if summary := strings.TrimSpace(conversationSummary); summary != "" {
		b.WriteString("Earlier Conversation Summary:\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	}
	b.WriteString("Conversation History:\n")
	for _, msg := range history {
		role := "User"
		if strings.EqualFold(msg.Role, "assistant") || strings.EqualFold(msg.Role, "model") {
			role = "Assistant"
		}
		fmt.Fprintf(&b, "%s: %s\n", role, msg.Content)
	}
	b.WriteString("\nFollow-up Question:\n")
	b.WriteString(question)
	b.WriteString("\n\nStandalone Question:")
	return b.String()
}

func BuildSummarizePrompt(existingSummary string, olderMessages []ChatMessage) string {
	var b strings.Builder
	if summary := strings.TrimSpace(existingSummary); summary != "" {
		b.WriteString("Existing Summary:\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	}
	b.WriteString("Messages to Fold Into Summary:\n")
	for _, msg := range olderMessages {
		role := "User"
		if strings.EqualFold(msg.Role, "assistant") || strings.EqualFold(msg.Role, "model") {
			role = "Assistant"
		}
		fmt.Fprintf(&b, "%s: %s\n", role, msg.Content)
	}
	b.WriteString("\nUpdated Rolling Summary:")
	return b.String()
}

func BuildFilterExtractPrompt(question string, availableFiles []string) string {
	var b strings.Builder
	if len(availableFiles) > 0 {
		b.WriteString("Available Documents:\n")
		for _, f := range availableFiles {
			b.WriteString("- ")
			b.WriteString(f)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("Question:\n")
	b.WriteString(strings.TrimSpace(question))
	b.WriteString("\n\nFilter JSON:")
	return b.String()
}

func BuildMemoryExtractPrompt(question, answer string) string {
	var b strings.Builder
	b.WriteString("User Message:\n")
	b.WriteString(strings.TrimSpace(question))
	if trimmedAns := strings.TrimSpace(answer); trimmedAns != "" {
		b.WriteString("\n\nAssistant Reply (context only, do not store doc facts):\n")
		b.WriteString(trimmedAns)
	}
	b.WriteString("\n\nExtracted Memories JSON:")
	return b.String()
}
