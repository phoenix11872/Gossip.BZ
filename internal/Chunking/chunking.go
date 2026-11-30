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

func NewMarkDownSplitter(chunkSize int, overlap int) *Splitter{
	return &Splitter{
		name: "markdown",
		splitter: textsplitter.NewMarkdownTextSplitter(
			textsplitter.WithChunkSize(chunkSize),
			textsplitter.WithChunkOverlap(overlap),
		),
	}
}
func NewRecursiveCharacterTextSplitter(chunkSize, overlap int) *Splitter{
	return &Splitter{
		name: "recursive character",
		splitter: textsplitter.NewRecursiveCharacter(
			textsplitter.WithChunkSize(chunkSize),
			textsplitter.WithChunkOverlap(overlap),
		),
	}
}
func (s *Splitter) Name() string {return s.name}


func (s *Splitter)Chunk(_ context.Context, doc docs.Document)([]Chunk, error){
    parts, err:= s.splitter.SplitText(doc.Content)
	if err!= nil{
		return nil, fmt.Errorf("failed to split text: %w", err)
	}
	cursor:=0
	lastHeading:= ""
	out := make([]Chunk,0, len(parts))
	for _, part:= range parts{
		text:= strings.TrimSpace(part)
		if text == ""{
			continue;
		}
		start, end:= locate(doc.Content, text, cursor)
		if start>=0{
			cursor = start + 1
		}
		// if heading, okay := headingFor(headings, start);okay{
		// 	lastHeading = heading
		// }
		out = append(out, Chunk{
			Text: text,
			Metadata: Metadata{
				DocumentUid: doc.DocumentUid,
				FileName: doc.FileName,
				Index: len(out),
				Start: start,
				End: end,
				SectionHeading: lastHeading,
			},
		})
	}
	if len(out) == 0{
		return nil, fmt.Errorf("no chunks found")
	}
	return out, nil
	
}

func locate(content string, text string, from int)(int, int){
	if from > len(content){
		return -1,-1
	}
	rel:= strings.Index(content[from:], text)
	if rel>=0{
		return from+rel, from + rel + len(text)
	}
	if abs:= strings.Index(content, text);abs>=0{
		return abs, abs + len(text)
	}
	return -1,-1
}