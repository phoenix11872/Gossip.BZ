package docs

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type failingReader struct {
	err error
}

func (f failingReader) Read(_ []byte) (int, error) {
	return 0, f.err
}

func TestNewDocument(t *testing.T) {
	tests := []struct {
		name      string
		content   []byte
		fileName  string
		wantErr   bool
		errSubstr string
	}{
		{
			name:      "empty bytes rejected",
			content:   []byte(""),
			fileName:  "empty.md",
			wantErr:   true,
			errSubstr: "empty",
		},
		{
			name:      "whitespace only rejected",
			content:   []byte("   \n\t\r\n  "),
			fileName:  "blank.txt",
			wantErr:   true,
			errSubstr: "empty",
		},
		{
			name:      "invalid utf8 rejected",
			content:   []byte{0xff, 0xfe, 0xfd, 0x61},
			fileName:  "bad.txt",
			wantErr:   true,
			errSubstr: "UTF-8",
		},
		{
			name:      "binary png header rejected",
			content:   []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d},
			fileName:  "image.png",
			wantErr:   true,
			errSubstr: "text file",
		},
		{
			name:     "valid markdown accepted",
			content:  []byte("# Title\n\nSome markdown content.\n"),
			fileName: "guide.md",
			wantErr:  false,
		},
		{
			name:     "valid plain text accepted",
			content:  []byte("Plain UTF-8 text with unicode: cafe"),
			fileName: "notes.txt",
			wantErr:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := NewDocument(tc.content, tc.fileName)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.errSubstr)
				}
				if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewDocument() error = %v", err)
			}
			if doc.DocumentUid == "" {
				t.Fatalf("expected non-empty DocumentUid")
			}
			if doc.FileName != tc.fileName {
				t.Fatalf("FileName = %q, want %q", doc.FileName, tc.fileName)
			}
			if doc.Content != string(tc.content) {
				t.Fatalf("Content mismatch: got %q, want %q", doc.Content, string(tc.content))
			}
		})
	}
}

func TestFromReader(t *testing.T) {
	t.Run("exact maxBytes succeeds", func(t *testing.T) {
		payload := []byte("0123456789")
		doc, err := FromReader(bytes.NewReader(payload), int64(len(payload)), "exact.txt")
		if err != nil {
			t.Fatalf("FromReader() error = %v", err)
		}
		if doc.Content != string(payload) {
			t.Fatalf("Content = %q, want %q", doc.Content, string(payload))
		}
	})

	t.Run("maxBytes plus one fails", func(t *testing.T) {
		payload := []byte("0123456789a")
		_, err := FromReader(bytes.NewReader(payload), 10, "large.txt")
		if err == nil {
			t.Fatalf("expected error for oversized document")
		}
		if !strings.Contains(err.Error(), "too large") {
			t.Fatalf("error = %q, want substring too large", err.Error())
		}
	})

	t.Run("reader error propagates", func(t *testing.T) {
		sentinel := errors.New("disk read failure")
		_, err := FromReader(failingReader{err: sentinel}, 1024, "broken.txt")
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected wrapped sentinel error, got %v", err)
		}
	})
}
