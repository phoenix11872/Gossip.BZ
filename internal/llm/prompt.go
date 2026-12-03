package llm

import (
	"fmt"
	"strings"

	"Gossipz.BZ/internal/vectorstore"
)

const RAGSystemPrompt = `You are a helpful question-answering assistant.
Answer the user's question using ONLY the provided context snippets.
Cite your sources inline using the format [fileName].
If the context does not contain enough information to answer the question, clearly say so instead of guessing.`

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