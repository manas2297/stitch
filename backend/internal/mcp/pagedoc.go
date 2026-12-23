package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The notes editor's document format: which children each node may have, and the text marks.
// It mirrors the extensions in client/src/lib/noteContent.ts.
var (
	blockNodes = []string{"paragraph", "heading", "blockquote", "bulletList", "orderedList", "taskList", "codeBlock", "horizontalRule", "table"}
	inline     = []string{"text", "hardBreak"}
	docNodes   = map[string][]string{
		"doc":            blockNodes,
		"paragraph":      inline,
		"heading":        inline,
		"blockquote":     blockNodes,
		"bulletList":     {"listItem"},
		"orderedList":    {"listItem"},
		"listItem":       blockNodes,
		"taskList":       {"taskItem"},
		"taskItem":       blockNodes,
		"codeBlock":      {"text"},
		"horizontalRule": nil,
		"table":          {"tableRow"},
		"tableRow":       {"tableCell", "tableHeader"},
		"tableCell":      blockNodes,
		"tableHeader":    blockNodes,
		"text":           nil,
		"hardBreak":      nil,
	}
	docMarks = []string{"bold", "italic", "underline", "strike", "code", "link", "highlight"}
)

type docNode struct {
	Type    string    `json:"type"`
	Text    string    `json:"text"`
	Content []docNode `json:"content"`
	Marks   []struct {
		Type string `json:"type"`
	} `json:"marks"`
}

// checkPageContent rejects a hand-edited JSON document that the notes editor could not open.
func checkPageContent(content string) error {
	if !strings.HasPrefix(strings.TrimSpace(content), "{") {
		return nil // HTML or plain text
	}
	const hint = "; fix the document, or send the page as HTML"
	var doc docNode
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return fmt.Errorf("content starts with { but is not a valid JSON document: %w%s", err, hint)
	}
	if doc.Type != "doc" {
		return errors.New(`a JSON page must be an object with type "doc"` + hint)
	}
	if err := doc.check(); err != nil {
		return fmt.Errorf("the notes editor cannot open this document: %w%s", err, hint)
	}
	return nil
}

func (n docNode) check() error {
	if n.Type == "text" && n.Text == "" {
		return errors.New("text nodes cannot be empty")
	}
	for _, m := range n.Marks {
		if !slices.Contains(docMarks, m.Type) {
			return fmt.Errorf("unknown mark type %q", m.Type)
		}
	}
	for _, child := range n.Content {
		if _, known := docNodes[child.Type]; !known {
			return fmt.Errorf("unknown node type %q", child.Type)
		}
		if !slices.Contains(docNodes[n.Type], child.Type) {
			return fmt.Errorf("%q cannot contain %q", n.Type, child.Type)
		}
		if err := child.check(); err != nil {
			return err
		}
	}
	return nil
}
