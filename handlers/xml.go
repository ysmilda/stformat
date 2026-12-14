package handlers

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ysmilda/stformat/formatter"
	"github.com/ysmilda/stformat/pkg/lexer"
)

// XMLHandler formats TwinCAT XML files that embed Structured Text
// inside <![CDATA[...]]> sections of <Declaration> and <ST> elements.
// Only the CDATA content is touched; all other XML bytes round-trip
// verbatim.
type XMLHandler struct{}

// Extensions returns the TwinCAT XML file extensions. Other XML files are left
// alone: an <ST> or <Declaration> element there need not hold Structured Text.
func (h *XMLHandler) Extensions() []string {
	return []string{".tcpou", ".tcgvl", ".tcdut", ".tcio"}
}

type xmlEdit struct {
	start, end int
	repl       []byte
}

// Format parses the XML, formats ST inside <Declaration> and <ST> CDATA
// sections, and returns the result with all untouched bytes unchanged.
func (h *XMLHandler) Format(contents []byte) ([]byte, error) {
	blocks, err := h.Blocks(contents)
	if err != nil {
		return nil, err
	}
	var edits []xmlEdit
	for _, b := range blocks {
		raw := b.Text
		inner := strings.TrimSpace(raw)
		// Follow the line ending of the block, or of the rest of the file
		// when the block is a single line and has none of its own. The XML
		// around it is never touched.
		ending := formatter.LineEnding(raw)
		if !strings.Contains(raw, "\n") {
			ending = formatter.LineEnding(string(contents))
		}
		formatted, err := formatter.Options{Ending: ending, Body: b.body}.Format(inner)
		if err != nil {
			return nil, inFile(err, contents, b.Offset+strings.Index(raw, inner))
		}
		// Declaration/implementation content starts and ends with a line
		// break so git diffs are per-line readable.
		wrapped := ending + strings.TrimRight(formatted, "\r\n") + ending
		if wrapped != raw {
			edits = append(edits, xmlEdit{
				start: b.start,
				end:   b.end,
				repl:  []byte("<![CDATA[" + wrapped + "]]>"),
			})
		}
	}
	return applyEdits(contents, edits), nil
}

// Blocks returns the Structured Text held in the <![CDATA[...]]> sections of
// <Declaration> and <ST> elements. Empty sections and sections that do not
// look like ST are left out.
func (h *XMLHandler) Blocks(contents []byte) ([]Block, error) {
	dec := xml.NewDecoder(bytes.NewReader(contents))

	var stack []string
	var blocks []Block

	tokStart := int64(0)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xml parse error: %w", err)
		}
		tokEnd := dec.InputOffset()

		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if isSTBlock(stack) && isCDATA(contents, tokStart, tokEnd) {
				// The text is taken from the file rather than from t: the
				// decoder turns every CRLF into LF, which would lose the
				// line ending of the block and shift every offset after a
				// line break.
				raw := string(contents[int(tokStart)+len("<![CDATA[") : int(tokEnd)-len("]]>")])
				if inner := strings.TrimSpace(raw); len(inner) > 0 && looksLikeST(inner) {
					blocks = append(blocks, Block{
						Text:   raw,
						Offset: int(tokStart) + len("<![CDATA["),
						start:  int(tokStart),
						end:    int(tokEnd),
						body:   stack[len(stack)-1] == "ST",
					})
				}
			}
		}
		tokStart = tokEnd
	}
	return blocks, nil
}

// inFile turns the line of a syntax error in an ST block, counted within the
// block, into the line of the file, given the offset at which the block's text
// starts. Other errors are returned as they are.
func inFile(err error, contents []byte, start int) error {
	var se *formatter.SyntaxError
	if !errors.As(err, &se) {
		return err
	}
	line := bytes.Count(contents[:start], []byte("\n")) + se.Line
	return &formatter.SyntaxError{Line: line, Msg: se.Msg}
}

// isSTBlock reports whether the top of the element stack is a standard
// TwinCAT ST container.
func isSTBlock(stack []string) bool {
	if len(stack) == 0 {
		return false
	}
	top := stack[len(stack)-1]
	return top == "Declaration" || top == "ST"
}

// isCDATA reports whether the token byte range in src is a whole CDATA section.
func isCDATA(src []byte, from, to int64) bool {
	if from < 0 || from >= to || int(to) > len(src) {
		return false
	}
	tok := src[from:to]
	return len(tok) >= len("<![CDATA[]]>") && bytes.HasPrefix(tok, []byte("<![CDATA[")) && bytes.HasSuffix(tok, []byte("]]>"))
}

// stStartKeywords are the keywords that a Structured Text section can begin
// with: a declaration, a VAR block, or the access modifier of a property
// accessor (PUBLIC, then its VAR block).
var stStartKeywords = []string{
	"TYPE", "FUNCTION", "FUNCTION_BLOCK", "PROGRAM", "INTERFACE",
	"CLASS", "METHOD", "PROPERTY", "ACTION", "STRUCT", "UNION", "NAMESPACE",
	"VAR", "VAR_INPUT", "VAR_OUTPUT", "VAR_IN_OUT", "VAR_TEMP", "VAR_GLOBAL",
	"VAR_EXTERNAL", "VAR_CONFIG", "VAR_STAT", "VAR_INST", "VAR_ACCESS", "VAR_GENERIC",
	"PUBLIC", "PRIVATE", "PROTECTED", "INTERNAL",
}

// looksLikeST is a guard to avoid reformatting text nodes that are not
// Structured Text. It requires either a structural marker (a statement
// terminator, an assignment, a call or an array) or a declaration keyword as
// the first token after any comments and pragmas. Counting words is not
// enough: prose such as "some prose, not code" is two words and would have its
// keywords uppercased.
func looksLikeST(s string) bool {
	if strings.ContainsAny(s, ";()[]") || strings.Contains(s, ":=") {
		return true
	}
	var words []string
	for _, tok := range lexer.Lex(s) {
		if !lexer.IsComment(tok.Type) && tok.Type != lexer.TokenEOF {
			words = append(words, strings.ToUpper(tok.Literal))
			if len(words) == 2 {
				break
			}
		}
	}
	if len(words) == 0 || !slices.Contains(stStartKeywords, words[0]) {
		return false
	}
	// An access modifier opens ST only in front of a VAR block, so that prose
	// such as "Public API" is left alone.
	if slices.Contains(accessModifiers, words[0]) {
		return len(words) == 2 && strings.HasPrefix(words[1], "VAR")
	}
	return true
}

// accessModifiers are the stStartKeywords that may start a property accessor.
var accessModifiers = []string{"PUBLIC", "PRIVATE", "PROTECTED", "INTERNAL"}

// applyEdits applies edits in ascending offset order, copying untouched
// spans between each replacement.
func applyEdits(src []byte, edits []xmlEdit) []byte {
	if len(edits) == 0 {
		return src
	}
	var out bytes.Buffer
	cursor := 0
	for _, e := range edits {
		// Edits are naturally in ascending order (token scan); apply in
		// place by copying untouched spans between them.
		if e.start < cursor {
			continue
		}
		out.Write(src[cursor:e.start])
		out.Write(e.repl)
		cursor = e.end
	}
	out.Write(src[cursor:])
	return out.Bytes()
}
