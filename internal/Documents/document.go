package docs

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Document struct {
	DocumentUid string
	Content     string
	FileName string
}



func NewDocument(content []byte, fileName string) (Document, error){
	if len(bytes.TrimSpace(content)) == 0{
		return Document{}, fmt.Errorf("document is empty")
	}
	if !utf8.Valid(content) || !strings.HasPrefix(http.DetectContentType(content), "text/") {
		return Document{}, fmt.Errorf("document is not valid UTF-8 or is not a text file")
	}

	return Document{
		DocumentUid: uuid.New().String(),
		Content:     string(content),
		FileName: fileName,
	}, nil
}

func FromReader(r io.Reader, maxBytes int64, fileName string)(Document, error){
	content, err:= io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err!= nil{
		return Document{}, fmt.Errorf("read document: %w", err)
	}
	if int64(len(content)) > maxBytes{
		return Document{}, fmt.Errorf("document too large: %d > %d", len(content), maxBytes)
	}
	return NewDocument(content, fileName)

}
