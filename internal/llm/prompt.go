package llm

import (
	"fmt"
	"strings"

	"Gossipz.BZ/internal/vectorstore"
)

const RAGSystemPrompt = `You are a helpful question-answering assistant.
Use the conversation history only to understand what the user is referring to in follow-up questions.
Answer the user's question using ONLY the provided context snippets.
Cite your sources inline using the format [fileName].
If the context does not contain enough information to answer the question, clearly say so instead of guessing.`

const RewriteSystemPrompt = `You rewrite follow-up questions into self-contained standalone search queries using the conversation history.
Rules:
- Resolve pronouns and implicit references (e.g. "it", "that", "the token") using the conversation history.
- Do NOT answer the question.
- Keep the rewritten query concise and faithful to the user's intent.
- If the question is already self-contained, return it unchanged.
- Output ONLY the rewritten question with no quotes or preamble.`

func BuildRAGUserPrompt(question string, hits []vectorstore.HIT) string {
	var b strings.Builder
	b.WriteString("Context:\n")
	for _, h := range hits {
		fmt.Fprintf(&b, "---\nSource: %s\n%s\n", h.FileName, h.Text)
	}
	b.WriteString("---\n\nQuestion:\n")
	b.WriteString(question)
	return b.String()
}

func BuildRewriteUserPrompt(question string, history []ChatMessage) string {
	var b strings.Builder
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